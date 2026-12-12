'use client'

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { BookOpen, Check, ChevronDown, FileText, Loader2, Pencil, Plus, RefreshCw, Search, Trash2, Upload, X } from 'lucide-react'
import EditorConfirmDialog from '@/components/documents/EditorConfirmDialog'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { useBotPanelRequest } from './BotAIConnectionRequest'
import { base, button, field, ghost, label, primary, secondary, subtitle } from './studio'

type Props = { value: string[]; change: (ids: string[]) => void; accountId: string }
type Article = { id: string; title: string; content: string; bot_count: number; updated_at: string; account_id: string }
type Reply = { success: boolean; articles?: Article[]; article?: Article }
type Modal = { current?: Article; deleting?: boolean }
const endpoint = base + '/library'
const titleSize = 120
const contentSize = 12_000
const botMax = 50
const accountMax = 100
const spin = <Loader2 size={16} className="shrink-0 motion-safe:animate-spin" aria-hidden />
const count = (s: string) => Array.from(s).length
const normalize = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().trim()
const articleUses = (n: number) => n === 0 ? 'Sin vincular' : n === 1 ? '1 bot' : n + ' bots'

function validArticle(article: Article | undefined, accountId: string): article is Article {
  return !!article?.id && article.account_id === accountId && !!article.updated_at &&
    typeof article.content === 'string' && typeof article.title === 'string' && Number.isSafeInteger(article.bot_count) && article.bot_count >= 0
}

/** Import into a temporary draft only, never upload the file or truncate its text. */
export function importedBotText(bytes: ArrayBuffer): string {
  let text: string
  try { text = new TextDecoder('utf-8', { fatal: true }).decode(bytes).replace(/\r\n?/g, '\n') }
  catch { throw new Error('Guarda el archivo de texto en formato UTF-8 y vuelve a intentarlo.') }
  if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/.test(text) || !text.trim()) throw new Error('Elige un archivo con texto legible.')
  if (count(text) > contentSize) throw new Error('El archivo supera los 12 000 caracteres. Divídelo en varios artículos.')
  return text
}

export default function BotLibrary(props: Props) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (scope === 'server' || isAuthIdentityChanging(scope) || !props.accountId) return null
  return <LibraryPanel key={scope + ':' + props.accountId} {...props} scope={scope} />
}

function LibraryPanel({ value, change, accountId, scope }: Props & { scope: string }) {
  const { busy, request } = useBotPanelRequest(scope)
  const [articles, setArticles] = useState<Article[]>()
  const [modal, setModal] = useState<Modal>()
  const [failure, setFailure] = useState('')
  const [notice, setNotice] = useState('')
  const [query, setQuery] = useState('')
  const [settled, setSettled] = useDebouncedValue(query)
  const [selectedOnly, setSelectedOnly] = useState(false)

  const load = useCallback(async () => {
    const response = await request<Reply>('load', endpoint)
    if (!response) return
    const rows = response.data?.articles
    if (!response.success || !response.data?.success || !Array.isArray(rows) || !rows.every(a => validArticle(a, accountId))) {
      setArticles(undefined)
      setFailure(response.status === 403 ? 'Necesitas permiso para consultar la biblioteca de esta cuenta.' : 'No se pudo cargar la biblioteca.')
      return
    }
    setFailure('')
    setArticles(rows)
  }, [accountId, request])
  useEffect(() => { void load() }, [load])

  function clearSearch() { setQuery(''); setSettled('') }
  function toggle(id: string) {
    setNotice('')
    if (value.includes(id)) change(value.filter(key => key !== id))
    else if (value.length < botMax) change([...value, id])
  }
  const needle = normalize(settled)
  const matches = articles?.filter(a => (!selectedOnly || value.includes(a.id)) &&
    (!needle || normalize(a.title + ' ' + a.content).includes(needle)))
  const missing = articles ? value.filter(id => !articles.some(a => a.id === id)) : []
  const pending = query !== settled || !!busy
  const maxed = value.length >= botMax

  return (
    <div className="min-w-0 space-y-4 text-sm text-slate-700">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <h3 className="text-base font-semibold text-slate-900">Biblioteca de la cuenta</h3>
          <p className={subtitle + ' mt-1'}>Selecciona lo que puede consultar este bot.</p>
        </div>
        <button type="button" className={secondary} disabled={!articles || articles.length >= accountMax || !!busy}
          onClick={() => { setModal({}); setNotice('') }}><Plus size={16} aria-hidden /> Nuevo artículo</button>
      </div>
      <p className="flex items-start gap-2 rounded-xl bg-slate-50 p-3 text-[13px] leading-5">
        <BookOpen size={16} className="mt-0.5 shrink-0 text-slate-500" aria-hidden />
        <span>Al guardar el bot, podrá compartir con OpenAI y tus contactos información de los artículos seleccionados. Incluye solo información pública.</span>
      </p>
      {failure && <div className="flex flex-wrap items-center justify-between gap-2 text-rose-700" role="alert">
        {failure}<button type="button" className={secondary} disabled={!!busy} onClick={load}>Reintentar</button>
      </div>}
      {notice && <p className="text-emerald-800" role="status">{notice}</p>}
      {!articles && !failure && <span role="status" className="flex items-center gap-2">{spin} Consultando biblioteca…</span>}
      {articles && <>
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-0 flex-[1_1_165px]">
            <Search size={16} aria-hidden className="pointer-events-none absolute left-3 top-3.5 text-slate-400" />
            <input aria-label="Buscar artículos" className={field + ' pl-9 pr-11'} placeholder="Buscar artículos" value={query} maxLength={120}
              onChange={e => e.target.value ? setQuery(e.target.value) : clearSearch()} />
            {query && <button type="button" aria-label="Limpiar búsqueda" className={ghost + ' absolute right-0 top-0'} onClick={clearSearch}>
              <X size={16} aria-hidden />
            </button>}
          </div>
          <button type="button" aria-pressed={selectedOnly} onClick={() => { setSelectedOnly(!selectedOnly); clearSearch() }}
            className={button + (selectedOnly ? ' bg-emerald-50 text-emerald-800' : ' bg-slate-100 hover:bg-slate-200')}>
            {selectedOnly ? 'Ver todos' : 'Selección (' + value.length + ')'}
          </button>
          <button type="button" className={ghost} disabled={pending} aria-label="Actualizar biblioteca" onClick={() => { setNotice(''); void load() }}>
            {pending ? spin : <RefreshCw size={16} aria-hidden />}
          </button>
        </div>
        {articles.length >= accountMax && <p className="text-amber-800">La cuenta alcanzó el máximo de 100 artículos.</p>}
        {maxed && <p className="text-amber-800">Ya vinculaste 50 artículos. Quita uno para elegir otro.</p>}
        {!!missing.length && <div role="alert" className="rounded-xl bg-amber-50 p-3 text-amber-900">
          <p>Hay artículos seleccionados que ya no existen en la cuenta.</p>
          <button type="button" disabled={!!busy} className={button + ' underline'} onClick={() => change(value.filter(id => !missing.includes(id)))}>Quitar de la selección ({missing.length})</button>
        </div>}
        <div aria-busy={pending} className="divide-y divide-slate-100 border-y border-slate-100">
          {!matches?.length && <div role="status" className="space-y-2 py-6 text-center">
            <FileText className="mx-auto h-6 w-6 text-slate-400" aria-hidden />
            <p className="font-medium text-slate-700">{pending ? 'Buscando…' : needle ? 'No hay coincidencias.' : selectedOnly ? 'Sin artículos seleccionados.' : 'Crea el primer artículo'}</p>
            {!pending && !selectedOnly && !needle && <p className={subtitle}>Por ejemplo, horarios de atención, formas de pago o políticas de cambios.</p>}
          </div>}
          {matches?.map(article => {
            const linked = value.includes(article.id)
            return <div className="py-3" key={article.id}>
              <div className="flex flex-wrap items-center gap-1">
                <label className="flex min-h-11 min-w-0 flex-[1_1_185px] cursor-pointer items-center gap-3">
                  <input type="checkbox" aria-label={'Vincular ' + article.title} checked={linked} disabled={pending || maxed && !linked}
                    className="h-5 w-5 shrink-0 cursor-pointer rounded accent-emerald-700 disabled:cursor-not-allowed" onChange={() => toggle(article.id)} />
                  <span className="min-w-0">
                    <span className={'block font-semibold [overflow-wrap:anywhere] ' + (linked ? 'text-emerald-800' : 'text-slate-900')}>{article.title}</span>
                    <span className="mt-0.5 block text-xs leading-5 text-slate-600">
                      {articleUses(article.bot_count)} · {new Date(article.updated_at).toLocaleDateString('es-PE')}
                    </span>
                  </span>
                </label>
                <div className="ml-auto flex">
                  <button type="button" className={ghost + ' min-w-11'} disabled={pending} aria-label={'Editar ' + article.title} onClick={() => { setModal({ current: article }); setNotice('') }}>
                    <Pencil size={16} aria-hidden />
                  </button>
                  <button type="button" className={ghost + ' min-w-11 hover:text-rose-700'} disabled={pending} aria-label={'Eliminar ' + article.title} onClick={() => { setModal({ current: article, deleting: true }); setNotice('') }}>
                    <Trash2 size={16} aria-hidden />
                  </button>
                </div>
              </div>
              <details className="group ml-8 text-[13px] leading-5 text-slate-600">
                <summary className="flex min-h-11 cursor-pointer items-center gap-2" aria-label={'Texto de ' + article.title}>
                  <span className="line-clamp-2 min-w-0 flex-1 [overflow-wrap:anywhere] group-open:hidden">{article.content}</span>
                  <span className="hidden group-open:inline">Ocultar texto</span>
                  <ChevronDown size={15} className="shrink-0 group-open:rotate-180" aria-hidden />
                </summary>
                <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{article.content}</p>
              </details>
            </div>
          })}
        </div>
      </>}
      {modal && <ArticleEditor current={modal.current} deleting={modal.deleting} scope={scope} accountId={accountId}
        canLink={!maxed} close={() => setModal(undefined)} reload={() => { setModal(undefined); void load() }}
        commit={(article, link) => {
          const id = article?.id ?? modal.current!.id
          const rest = (articles || []).filter(row => row.id !== id)
          setArticles(article ? [article, ...rest] : rest)
          if (!article && value.includes(id)) change(value.filter(key => key !== id))
          if (article && link && !value.includes(id) && value.length < botMax) change([...value, id])
          setNotice(!article ? 'Artículo eliminado de la cuenta.' : link ? 'Artículo creado. Guarda el bot para vincularlo.' : 'Artículo guardado en la biblioteca.')
          setModal(undefined)
          clearSearch()
          setSelectedOnly(false)
        }} />}
    </div>
  )
}

function ArticleEditor({ current, deleting, scope, accountId, canLink, close, reload, commit }: {
  current?: Article; deleting?: boolean; scope: string; accountId: string; canLink: boolean
  close: () => void; reload: () => void; commit: (article?: Article, link?: boolean) => void
}) {
  const { busy, request } = useBotPanelRequest(scope)
  const [title, setTitle] = useState(current?.title ?? '')
  const [content, setContent] = useState(current?.content ?? '')
  const [link, setLink] = useState(!current && canLink)
  const [review, setReview] = useState<'discard' | 'shared'>()
  const [error, setError] = useState('')
  const [obsolete, setObsolete] = useState(false)
  const [reading, setReading] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  const reader = useRef<FileReader | null>(null)
  useEffect(() => () => { reader.current?.abort(); reader.current = null }, [])
  const locked = !!busy || reading
  const dirty = title.trim() !== (current?.title ?? '') || content.trim() !== (current?.content ?? '')
  const invalid = count(title) > titleSize || count(content) > contentSize || !title.trim() || !content.trim()
  const cancel = () => {
    if (locked) return
    if (review) setReview(undefined)
    else if (dirty && !obsolete) setReview('discard')
    else close()
  }

  const importFile = (source?: File) => {
    if (!source || locked) return
    setError('')
    if (!/\.txt$/i.test(source.name) || source.size > contentSize * 4 + 3) {
      setError('Elige un archivo .txt en UTF-8 de hasta 12 000 caracteres.')
      return
    }
    const task = new FileReader()
    reader.current = task
    setReading(true)
    task.onloadend = () => {
      if (reader.current !== task || getAuthScope() !== scope) return
      reader.current = null
      setReading(false)
      if (task.error || !task.result || typeof task.result === 'string') { setError('No se pudo leer el archivo.'); return }
      try {
        setContent(importedBotText(task.result))
        if (!title.trim()) setTitle(Array.from(source.name.replace(/\.txt$/i, '')).slice(0, titleSize).join(''))
      } catch (cause) {
        setError(cause instanceof Error ? cause.message : 'Revisa el archivo de texto.')
      }
    }
    task.readAsArrayBuffer(source)
  }

  const save = async () => {
    if (locked || obsolete || (!deleting && (invalid || !dirty))) return
    if (!deleting && current?.bot_count && review !== 'shared') { setReview('shared'); return }
    setError('')
    const response = await request<Reply>('write', endpoint + (current ? '/' + encodeURIComponent(current.id) : ''), {
      method: deleting ? 'DELETE' : current ? 'PUT' : 'POST',
      body: { account_id: accountId, updated_at: current?.updated_at, bot_count: current?.bot_count,
        ...(!deleting && { title: title.trim(), content: content.trim() }) },
    })
    if (!response) return
    setReview(undefined)
    if (response.success && response.data?.success) {
      if (deleting) { commit(); return }
      if (validArticle(response.data.article, accountId) && (!current || response.data.article.id === current.id)) {
        commit(response.data.article, link)
        return
      }
    }
    if (response.status === 409 || response.status === 404 || response.success || !response.status || response.status === 408) {
      setObsolete(true)
      setError('La biblioteca cambió o no se pudo confirmar el resultado. Revisa tu texto antes de recargar. Al recargar se descartarán los cambios locales.')
    } else setError(response.status === 403 ? 'No tienes permiso para cambiar la biblioteca.' : 'No se pudo guardar el cambio. Vuelve a intentarlo.')
  }

  const confirmDelete = deleting && current
  const danger = button + ' bg-rose-700 text-white hover:bg-rose-800'
  return <EditorConfirmDialog title={review === 'discard' ? '¿Descartar los cambios?' : review === 'shared' ? '¿Actualizar el artículo compartido?' :
    confirmDelete ? '¿Eliminar de la biblioteca?' : current ? 'Editar artículo' : 'Nuevo artículo'}
    onCancel={cancel} actions={<>
      <button type="button" className={secondary} disabled={locked} onClick={cancel}>{review ? 'Volver' : 'Cancelar'}</button>
      {review === 'discard' ? <button type="button" className={danger} onClick={close}>Descartar</button> :
        obsolete ? <button type="button" className={primary} onClick={reload}>Recargar biblioteca</button> :
          <button type="button" className={confirmDelete ? danger : primary} disabled={locked || (!deleting && (!dirty || invalid))} onClick={() => void save()}>
            {busy ? spin : !deleting && <Check size={16} aria-hidden />}
            {deleting ? 'Eliminar artículo' : review === 'shared' ? 'Actualizar para todos' : current ? 'Guardar artículo' : 'Crear artículo'}
          </button>}
    </>}>
    {review === 'discard' ? <p>Perderás los cambios que no guardaste en la biblioteca.</p> :
      review === 'shared' && current ? <p className="[overflow-wrap:anywhere]">«{current.title}» ya está vinculado a {articleUses(current.bot_count)}. Todos podrán usar el contenido nuevo en cuanto guardes, aunque no guardes el bot.</p> :
        confirmDelete ? <p className="[overflow-wrap:anywhere]">«{current.title}» se eliminará de la cuenta{current.bot_count ? ' y se quitará de ' + articleUses(current.bot_count) : ''}. Esta acción es permanente.</p> :
          <fieldset className="min-w-0 space-y-3" disabled={locked}>
            <p>El texto debe ser público. Los bots vinculados podrán compartirlo con OpenAI y los contactos.</p>
            <label className={label}>Título
              <input aria-label="Título" className={field} value={title} readOnly={obsolete} aria-invalid={count(title) > titleSize} onChange={e => { setTitle(e.target.value); setError('') }} placeholder="Ej. Formas de pago" />
            </label>
            {count(title) > titleSize && <p role="alert" className="text-rose-700">El título admite hasta 120 caracteres.</p>}
            <label className={label}>Contenido
              <textarea className={field + ' resize-y'} rows={7} aria-label="Contenido" value={content} readOnly={obsolete} aria-invalid={count(content) > contentSize} onChange={e => { setContent(e.target.value); setError('') }}
                placeholder="Explica lo que debería saber una persona que consulta este tema." />
            </label>
            <div className="flex flex-wrap items-center justify-between gap-1">
              <span className={'text-xs tabular-nums ' + (count(content) > contentSize ? 'text-rose-700' : '')}>{count(content).toLocaleString('es-PE')} / 12 000 caracteres</span>
              {!content && <>
                <input hidden ref={file} type="file" accept=".txt,text/plain" aria-label="Archivo de texto"
                  onChange={e => { importFile(e.target.files?.[0]); e.target.value = '' }} />
                <button type="button" className={ghost} onClick={() => file.current?.click()}>{reading ? spin : <Upload size={16} aria-hidden />} Importar .txt</button>
              </>}
            </div>
            {!current && canLink && !obsolete && <label className="flex min-h-11 items-center gap-2">
              <input type="checkbox" checked={link} className="h-4 w-4 shrink-0 accent-emerald-700" onChange={e => setLink(e.target.checked)} />
              Seleccionarlo para este bot
            </label>}
          </fieldset>}
    {(review === 'shared' || confirmDelete) && !!current?.bot_count &&
      <p className="mt-3 rounded-xl bg-amber-50 p-3 text-amber-900">Se borrará la memoria de conversación de los bots vinculados y se cancelarán sus seguimientos y confirmaciones pendientes.</p>}
    {error && <p role="alert" className="mt-2 text-rose-700">{error}</p>}
  </EditorConfirmDialog>
}
