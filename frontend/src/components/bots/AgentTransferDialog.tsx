'use client'

import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { ArrowRight, ArrowRightLeft, Check, ChevronDown, Download, FileCheck2, FileUp, Info, Leaf, Loader2, ShieldCheck, Upload } from 'lucide-react'
import { v4 as newOperation } from 'uuid'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { input, primary, quiet, secondary } from './BotFields'
import { blankProfile, type Assistant, type Snapshot } from './botStudio'
import { RequestFields, ReviewSections, TransferOptions } from './AgentTransferSections'
import { AgentCatalogComparison } from './AgentCatalogComparison'
import {
  emptyChoice, exportFile, fileView, hasContent, keys, maxFileBytes, rowCapacity, sectionsFor,
  type Choice, type Official, type Picture, type SignedAgentFile, type TransferResult,
} from './agentTransfer'
import { useAgentTransfer, type TransferAccess } from './useAgentTransfer'

type Mode = 'catalog' | 'import' | 'export'
type Props = {
  snapshot: Snapshot; user: string; mode: Mode; bot?: Assistant; unsaved: boolean
  onClose: () => void; onAccessFailure: TransferAccess; onSaved: (id: string) => Promise<void>
}

function Tip({ children, warn = false }: { children: ReactNode; warn?: boolean }) {
  return <div className={'flex items-start gap-2 rounded-xl px-3 py-2.5 text-xs leading-5 ' +
    (warn ? 'bg-amber-50 text-amber-900' : 'bg-slate-50 text-slate-700')}>
    <Info size={15} className="mt-0.5 shrink-0" /><div>{children}</div>
  </div>
}

function CatalogContents({ item }: { item: Official }) {
  return <>
    <div className="space-y-3 rounded-2xl border border-emerald-100 bg-emerald-50/50 p-4">
      <div className="flex gap-2 text-[13px] font-semibold text-emerald-900"><ShieldCheck size={17} />Base de voz de Nueva Acrópolis</div>
      <p className="text-[13px] leading-5 text-slate-700">Se presenta como asistente virtual, con un trato cálido y servicial. Puedes personalizar el tono y editar las instrucciones de tu copia.</p>
      <RequestFields policy={item.proposed_request_policy} />
    </div>
    <details className="group rounded-xl border border-slate-200 text-[13px]">
      <summary className="flex min-h-12 cursor-pointer list-none items-center justify-between gap-2 px-3 font-semibold text-slate-800">
        Ver las {item.editable_instructions.length} instrucciones editables
        <ChevronDown className="shrink-0 transition-transform group-open:rotate-180 motion-reduce:transition-none" size={15} />
      </summary>
      <ol className="mx-3 list-decimal space-y-3 border-t border-slate-100 py-3 pl-6 text-xs leading-5 text-slate-700 marker:font-semibold marker:text-emerald-700">
        {item.editable_instructions.map(row => <li key={row.key} className="pl-1">{row.text}</li>)}
      </ol>
      <p className="px-3 pb-3 text-[11px] text-slate-500">Versión de la plantilla · {item.version}</p>
    </details>
    <Tip>Añade los eventos de tu filial en Agenda y completa la información verificada antes de probar. Ninguna línea se conectará automáticamente.</Tip>
  </>
}

function FileChooser({ fileName, onFile }: { fileName: string; onFile: (file: File) => void }) {
  const [over, setOver] = useState(false)
  return <label onDragOver={event => { event.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)}
    onDrop={event => {
      event.preventDefault()
      setOver(false)
      if (event.dataTransfer.files[0]) onFile(event.dataTransfer.files[0])
    }}
    className={'relative flex min-h-14 cursor-pointer items-center justify-center gap-3 rounded-2xl border px-4 text-center transition-colors focus-within:ring-2 focus-within:ring-emerald-500 ' +
      (fileName ? 'text-emerald-800' : 'flex-col border-dashed py-7 text-slate-700') +
      (over ? ' border-emerald-500 bg-emerald-50' : fileName ? ' border-emerald-200 bg-emerald-50/40 hover:border-emerald-500' : ' border-slate-300 hover:border-emerald-500 hover:bg-emerald-50/40')}>
    <input type="file" accept=".json,application/json" aria-label="Elegir archivo de agente" className="sr-only"
      onChange={event => { const file = event.target.files?.[0]; event.target.value = ''; if (file) onFile(file) }} />
    {fileName ? <><FileCheck2 size={18} className="shrink-0" /><span className="min-w-0 flex-1 truncate text-left text-[13px] font-semibold">{fileName}</span><span className="text-xs font-medium">Cambiar</span></>
      : <><span className="grid size-11 place-items-center rounded-2xl bg-slate-100 text-emerald-700"><FileUp size={21} /></span>
        <span><b className="block text-sm font-semibold text-slate-900">Elige o arrastra un archivo de agente</b>
        <span className="mt-1 block text-xs text-slate-600">Exportado desde Clarín · JSON · Hasta 55 MB</span></span></>}
  </label>
}

export default function AgentTransferDialog({ snapshot, user, mode: initial, bot, unsaved, onClose, onSaved, onAccessFailure }: Props) {
  const { send, busy, error, setError, mounted } = useAgentTransfer(snapshot.account_id, user, onAccessFailure)
  const [mode, setMode] = useState(initial)
  const [catalog, setCatalog] = useState<{ item: Official; token: string }>()
  const [comparison, setComparison] = useState<{ item: Official; source: Record<string, string> }>()
  const [operation] = useState(() => newOperation())
  const [targetID, setTargetID] = useState(bot?.id || '')
  const [name, setName] = useState('')
  const [choice, setChoice] = useState<Choice>(emptyChoice)
  const [fictional, setFictional] = useState(false)
  const [upload, setUpload] = useState<{ file: SignedAgentFile; name: string; inspect: TransferResult }>()
  const [externalCandidate, setExternalCandidate] = useState<File>()
  const [externalReviewed, setExternalReviewed] = useState(false)
  const external = upload?.inspect.external_copy === true
  const [review, setReview] = useState<TransferResult>()
  const [writing, setWriting] = useState(false)
  const [reading, setReading] = useState(false)
  const owner = useRef<HTMLDivElement>(null)
  const readingRef = useRef(false)
  const importing = mode === 'import'
  const official = mode === 'catalog'
  const waiting = busy || writing || reading
  const keyRevision = snapshot.state.key_revision
  const target = snapshot.state.bots.find(b => b.id === targetID)
  const full = snapshot.state.bots.length >= snapshot.max_bots
  const incoming = upload?.inspect.sections ? fileView(upload.inspect.sections) : undefined
  const showName = official || (importing && !target)
  const canSwap = !official && bot && !review && !comparison

  useLayoutEffect(() => {
    const scroll = owner.current?.closest('[data-admin-dialog-scroll-owner]')
    if (scroll) scroll.scrollTop = 0
  }, [mode, review, comparison])

  const fetchCatalog = useCallback(async () => {
    const result = await send('/templates')
    if (!result) return
    const item = result.templates?.find(t => t.template === 'nueva_acropolis')
    if (!item || !result.token || keyRevision !== result.key_revision) {
      setError('La plantilla no está disponible. Actualiza la lista de agentes para comprobar el acceso.')
      return
    }
    setCatalog({ item, token: result.token })
  }, [keyRevision, send, setError])
  useEffect(() => { if (official) void fetchCatalog() }, [official, fetchCatalog])

  async function compareTemplate() {
    if (!bot || waiting) return
    const result = await send('/templates?bot_id=' + encodeURIComponent(bot.id) + '&revision=' + bot.revision)
    if (!result) return
    const item = result.templates?.find(t => t.template === 'nueva_acropolis')
    if (item && result.source_rows) setComparison({ item, source: result.source_rows })
    else setError('La plantilla ya no está disponible. Tu copia se conserva.')
  }

  const transfer = {
    target: { bot_id: target?.id, revision: target?.revision || 0, key_revision: keyRevision },
    name: target ? undefined : name.trim(),
    selection: choice, operation_id: operation,
    ...(external ? { external_copy: true } : {}),
  }

  function switchMode(next: Mode) {
    if (mode === next || waiting) return
    setMode(next)
    setChoice(emptyChoice())
    setFictional(false)
    setUpload(undefined)
    setExternalCandidate(undefined)
    setExternalReviewed(false)
    setReview(undefined)
    setError('')
  }

  async function inspect(file: File, asExternal = false) {
    if (readingRef.current || waiting) return
    setError('')
    setUpload(undefined)
    setExternalCandidate(undefined)
    setExternalReviewed(false)
    setChoice(emptyChoice())
    if (!file.size || file.size > maxFileBytes || !/\.json$/i.test(file.name)) {
      setError('Elige un archivo JSON de Clarín de hasta 55 MB.')
      return
    }
    readingRef.current = true
    setReading(true)
    try {
      const packageFile = JSON.parse(await file.text()) as SignedAgentFile
      if (!mounted.current) return
      if (packageFile?.format !== 'clarin-agent' || !packageFile.signature || !packageFile.sections) {
        setError('Este archivo no corresponde a un agente exportado desde Clarín.')
        return
      }
      const data = await send('/transfer/preview', {
        target: asExternal ? { revision: 0, key_revision: keyRevision } : transfer.target,
        operation_id: operation, selection: emptyChoice(), file: packageFile,
        ...(asExternal ? { external_copy: true } : {}),
      })
      if (!data) return
      if (!asExternal && data.external_available) {
        setExternalCandidate(file)
        return
      }
      if (asExternal !== !!data.external_copy || !data.sections || !data.available?.length || !data.available.every(k => keys.includes(k))) {
        setError('No se pudieron comprobar las secciones. Vuelve a exportar el archivo.')
        return
      }
      if (asExternal) setTargetID('')
      setUpload({ file: packageFile, name: file.name, inspect: data })
    } catch {
      if (mounted.current) setError('No se pudo leer el archivo. Vuelve a exportarlo desde Clarín.')
    } finally {
      readingRef.current = false
      if (mounted.current) setReading(false)
    }
  }

  const mandatoryReplace = target && choice.sections.some(k =>
    (k === 'personality' || k === 'requests' || (k === 'voice' && target.profile.voice !== incoming?.voice)) &&
    hasContent(target.profile, k) && !choice.replace.includes(k))
  const capacity = importing && incoming && rowCapacity(target?.profile || blankProfile, incoming, choice)
  const needsApproval = importing && choice.sections.includes('requests') && !choice.accept_policy
  const blocked = waiting || (showName && (!name.trim() || full)) || (external && (!!target || (!!review && !externalReviewed))) ||
    (official ? !catalog : !choice.sections.length || (importing
      ? !upload || !!capacity || !!mandatoryReplace || needsApproval || unsaved
      : !bot || (choice.sections.includes('examples') && !fictional)))

  async function proceed() {
    if (blocked) return
    setError('')
    if (mode === 'export' && bot) {
      if (review?.file) {
        exportFile(review.file)
        onClose()
        return
      }
      const result = await send('/' + bot.id + '/transfer/export', {
        revision: bot.revision, key_revision: keyRevision, sections: choice.sections, fictional_examples: fictional,
      })
      if (result?.file) setReview(result)
      else if (result) setError('No se pudo comprobar el archivo de descarga.')
      return
    }
    if (importing && upload && !review) {
      const result = await send('/transfer/preview', { ...transfer, file: upload.file })
      if (result?.token && result.draft && external === !!result.external_copy) setReview(result)
      else if (result) setError('No se pudo comparar el borrador. Actualiza la lista e inténtalo de nuevo.')
      return
    }
    setWriting(true)
    try {
      const result = official && catalog ? await send('/templates/nueva_acropolis/draft', {
        name: name.trim(), operation_id: operation, version: catalog.item.version, token: catalog.token, key_revision: keyRevision,
      }, true) : await send('/transfer/confirm', { ...transfer, file: upload?.file, token: review?.token,
        ...(external ? { reviewed_external: externalReviewed } : {}) }, true)
      if (result?.bot_id) await onSaved(result.bot_id)
      else if (result) setError('No se pudo confirmar el guardado. Actualiza tu lista de agentes.')
    } finally {
      if (mounted.current) setWriting(false)
    }
  }

  const title = comparison ? 'Comparar con la plantilla' : official ? 'Importar skill Nueva Acrópolis'
    : review ? (importing ? 'Revisar cambios' : 'Revisar archivo') : (bot ? 'Archivo del agente' : 'Importar archivo')
  const description = comparison ? bot?.profile.name + ' · Revisión ' + bot?.revision : official ? 'Crea un borrador independiente con la plantilla oficial.'
    : review ? (importing ? (target ? target.profile.name + ' · Revisión ' + target.revision : 'Crear el agente ' + name.trim()) : 'Solo se descargarán las secciones que aparecen aquí.')
      : bot ? 'Comparte una copia o actualiza un borrador desde un archivo.' : 'Crea un borrador o actualiza uno existente.'
  const noChange = review?.same_draft && !choice.sections.includes('images')
  const action = noChange ? 'Cerrar' : review?.same_draft ? 'Añadir a la biblioteca' : official ? 'Crear borrador'
    : review ? (importing ? (target ? 'Guardar cambios' : 'Crear borrador') : 'Descargar archivo')
      : importing ? 'Comparar' : 'Revisar archivo'
  const pictures: Picture[] = importing
    ? (upload?.inspect.images || []).map(image => ({ label: image.name, src: 'data:image/jpeg;base64,' + image.thumbnail }))
    : (review?.file?.assets || []).map((image, i) => ({ label: 'Imagen ' + (i + 1), src: 'data:image/' + (image.ext === '.png' ? 'png' : 'jpeg') + ';base64,' + image.data }))

  return <AdminFormDialog open size={official ? 'account' : 'user'} title={title} icon={official ? Leaf : bot ? ArrowRightLeft : FileUp}
    description={description} busy={writing} onClose={onClose} bodyClassName="!py-4"
    footer={comparison ? <button type="button" className={secondary} onClick={() => setComparison(undefined)}>Volver al archivo</button> : <div className="w-full space-y-2">
      {(error || capacity) && <p role="alert" className="text-xs leading-5 text-rose-800">{error || capacity}</p>}
      {!review && importing && mandatoryReplace && !error && <p className="text-xs leading-5 text-amber-900">Confirma los reemplazos o desmarca las secciones que prefieras conservar.</p>}
      <div className="flex flex-wrap items-center justify-end gap-2">
        {review ? <button type="button" disabled={waiting} className={secondary} onClick={() => { setReview(undefined); setExternalReviewed(false); setError('') }}>Atrás</button>
          : <button type="button" disabled={writing} className={quiet} onClick={onClose}>Cancelar</button>}
        {official && error && !waiting && <button type="button" className={secondary} onClick={() => void fetchCatalog()}>Actualizar</button>}
        <button type="button" className={primary} disabled={blocked} onClick={() => noChange ? onClose() : void proceed()}>
          {waiting ? <Loader2 className="motion-safe:animate-spin" size={16} /> : !review && !official ? <ArrowRight size={16} /> : review?.file ? <Download size={16} /> : <Check size={16} />}
          {waiting ? writing ? 'Guardando…' : 'Verificando…' : action}
        </button>
      </div>
    </div>}>
    <fieldset disabled={waiting && (!official || writing)} className="min-w-0">
      <div ref={owner} className="space-y-3.5">
        {canSwap && <div role="group" aria-label="Acción con archivo" className="grid grid-cols-2 gap-1 rounded-xl bg-slate-100 p-1">
          {(['export', 'import'] as const).map(k => <button type="button" key={k} aria-pressed={mode === k} onClick={() => switchMode(k)}
            className={'inline-flex min-h-11 min-w-0 items-center justify-center gap-1.5 rounded-lg px-1 text-[13px] font-semibold transition-colors ' +
              (mode === k ? 'bg-white text-emerald-800 shadow-sm' : 'text-slate-600 hover:bg-white/60')}>
            {k === 'export' ? <Download size={15} /> : <Upload size={15} />}{k === 'export' ? 'Exportar' : 'Importar archivo'}
          </button>)}
        </div>}
        {comparison && bot ? <AgentCatalogComparison {...comparison} profile={bot.profile} /> : review ? <>
          {review.same_draft ? <Tip>El borrador ya coincide. Se conservan la revisión y las pruebas realizadas.</Tip>
            : importing ? <Tip>{target?.publication?.active
              ? 'Solo cambia el borrador. La versión publicada seguirá atendiendo hasta que pruebes y actives esta copia.'
              : 'Se guardará un borrador. Podrás probarlo en privado antes de activar la atención por WhatsApp.'}</Tip>
            : <Tip warn>Cualquier persona que reciba el archivo podrá leerlo. Revisa las secciones antes de descargar.</Tip>}
          {!!review.warnings?.length && <Tip warn>{review.warnings.map(w => <p key={w}>{w}</p>)}</Tip>}
          <ReviewSections selected={keys.filter(k => choice.sections.includes(k))} pictures={pictures}
            before={importing ? target?.profile : undefined} replace={choice.replace} same={review.same_draft}
            profile={review.draft || fileView(review.file!.sections)} />
          {external && <label className="flex min-h-11 cursor-pointer items-center gap-2.5 rounded-xl bg-amber-50 px-3 py-2 text-xs font-semibold leading-5 text-amber-950">
            <input type="checkbox" className="size-4 shrink-0 accent-emerald-700" checked={externalReviewed}
              onChange={e => setExternalReviewed(e.target.checked)} />
            He revisado el contenido de origen sin verificar y quiero crear un borrador independiente.
          </label>}
          {importing && <p className="text-xs leading-5 text-slate-600">Las secciones omitidas se conservan. Los eventos vinculados, líneas y permisos pertenecen a cada cuenta.</p>}
        </> : <>
          {!official && unsaved && <Tip warn>{importing ? 'Guarda o descarta los cambios pendientes antes de importar.' : 'Solo se exportará la última revisión guardada.'}</Tip>}
          {importing && !unsaved && !external && !!snapshot.state.bots.length && <label className="block space-y-1.5 text-[13px] font-semibold text-slate-800">
            <span>Destino del archivo</span>
            <select className={input + ' min-h-11 font-normal'} value={targetID} onChange={e => {
              setTargetID(e.target.value); setChoice({ ...choice, accept_policy: false, replace: [] }); setError('')
            }}>
              <option value="" disabled={full}>Crear agente nuevo{full ? ' · Límite alcanzado' : ''}</option>
              {snapshot.state.bots.map(item => <option key={item.id} value={item.id}>Actualizar · {item.profile.name}</option>)}
            </select>
          </label>}
          {showName && !unsaved && <label className="block space-y-1.5 text-[13px] font-semibold text-slate-800">
            <span>Nombre del nuevo agente</span>
            <input className={input + ' min-h-11 font-normal'} autoComplete="off" maxLength={64} value={name} onChange={e => setName(e.target.value)}
              placeholder={official ? 'Ej. Asistente de Nueva Acrópolis' : 'Ej. Luna · Atención'} />
          </label>}
          {official && catalog && <CatalogContents item={catalog.item} />}
          {importing && !unsaved && <>
            <FileChooser fileName={upload?.name || externalCandidate?.name || ''} onFile={file => void inspect(file)} />
            {externalCandidate && <div role="alert" className="space-y-2 rounded-xl bg-amber-50 p-3 text-xs leading-5 text-amber-950">
              <strong>No pudimos verificar el origen del archivo.</strong>
              <p>Puede venir de otra instalación o haber sido modificado. Si conoces su origen, puedes revisar su contenido y crear un borrador nuevo. Los agentes actuales se conservarán.</p>
              {full ? <p>La cuenta ya tiene el máximo de agentes.</p> :
                <button type="button" className={secondary} onClick={() => void inspect(externalCandidate, true)}>Revisar como copia externa</button>}
            </div>}
            {external && <Tip warn>
              <p><b>Copia externa · Nuevo borrador.</b> Revisa las instrucciones y las imágenes antes de guardar. La reserva automática y el recordatorio se configuran después en Agenda.</p>
              {upload?.inspect.voice_excluded && <p className="mt-1">Se omitió la voz de Nueva Acrópolis porque la plantilla no está habilitada en esta cuenta. Puedes importar las demás secciones.</p>}
            </Tip>}
            {upload && incoming && !target && <div className="flex justify-end">
              <button type="button" className={quiet} onClick={() => {
                const available = upload.inspect.available || []
                setChoice({ ...emptyChoice(), sections: choice.sections.length === available.length ? [] : [...available] })
                setError('')
              }}>{choice.sections.length === upload.inspect.available?.length ? 'Quitar selección' : 'Seleccionar todo'}</button>
            </div>}
            {upload && incoming && <TransferOptions available={upload.inspect.available || []} source={incoming} choice={choice} pictures={pictures}
              change={v => {setChoice(v); setError('')}} target={target?.profile} importing />}
            {choice.sections.includes('agenda') && !choice.sections.includes('images') && incoming && hasContent(incoming, 'images') &&
              <Tip warn>Se quitarán las imágenes y condiciones de envío de las fichas importadas.</Tip>}
          </>}
          {mode === 'export' && bot && <>
            <p className="text-[13px] leading-5 text-slate-700">Elige qué compartir de <strong className="font-semibold text-slate-900">{bot.profile.name}</strong>. Las líneas, claves, permisos, ajustes de memoria, seguimiento e historial quedan fuera.</p>
            <TransferOptions available={sectionsFor(bot.profile)} source={bot.profile} choice={choice} importing={false}
              change={v => { setChoice(v); setError(''); if (!v.sections.includes('examples')) setFictional(false) }} />
            {snapshot.state.catalog_enabled && bot.profile.voice && <button type="button" onClick={() => void compareTemplate()}
              className={quiet + ' text-emerald-800 hover:bg-emerald-50'}><Leaf size={15} />Comparar con la plantilla</button>}
            {choice.sections.includes('examples') && <label className="flex min-h-11 cursor-pointer items-center gap-2.5 text-xs leading-5 text-slate-700">
              <input type="checkbox" checked={fictional} onChange={() => setFictional(!fictional)} className="size-4 shrink-0 accent-emerald-700" />
              Confirmo que los ejemplos son inventados y no contienen datos de clientes.
            </label>}
          </>}
        </>}
      </div>
    </fieldset>
  </AdminFormDialog>
}
