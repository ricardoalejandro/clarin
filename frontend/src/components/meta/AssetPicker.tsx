'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { Check, Clapperboard, ImageIcon, Images, Search } from 'lucide-react'
import { api } from '@/lib/api'
import { SearchRequestLifecycle } from '@/lib/searchRequestLifecycle'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { InlineError, Spinner } from './Controls'
import { dateLabel, mediaId, type Owner } from './model'
import { StudioDialog, studioField, studioPrimary, studioSecondary } from './StudioDialog'
import { messageFor, studioHeaders, type Studio } from './useStudio'

export interface StudioAsset {
  id: string
  name: string
  url: string
  kind: 'image' | 'video'
  size: number
  created_at: string
  thumbnail?: string
}
type Listing = { assets: StudioAsset[]; has_more: boolean }

export function AssetPicker({ owner, accept, count, inUse, onChoose, onClose, checkAccess }: {
  checkAccess: Studio['checkAccess']
  owner: Owner; accept: string; count: number; inUse: string[]
  onChoose: (selection: StudioAsset[]) => void; onClose: () => void
}) {
  const [results, setResults] = useState<Listing>()
  const [selection, setSelection] = useState<StudioAsset[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [query, setQuery] = useState('')
  const search = useRef(new SearchRequestLifecycle())
  const edited = useRef(false)
  const { user, account } = owner

  const load = useCallback(async (cursor?: StudioAsset) => {
    const lifecycle = search.current
    const lease = lifecycle.begin()
    setError('')
    setLoading(true)
    try {
      const extensions = accept.split(',').filter(ext => ext !== '.jpeg')
      const result = await api<Listing>('/api/meta/assets/list', {
        method: 'POST', cache: 'no-store', signal: lease.signal, headers: studioHeaders({ user, account }),
        body: JSON.stringify({ query: query.trim(), extensions, id: cursor?.id, before: cursor?.created_at }),
      })
      if (!lifecycle.isCurrent(lease) || !checkAccess(result)) return
      const data = result.data
      if (!result.success || !Array.isArray(data?.assets) || data.assets.some(a => mediaId(a.url) !== a.id)) {
        throw new Error(result.error || 'No se pudo consultar tu biblioteca.')
      }
      setResults(prev => ({ assets: cursor ? [...(prev?.assets || []), ...data.assets] : data.assets, has_more: data.has_more }))
    } catch (e) {
      if (lifecycle.isCurrent(lease)) setError(messageFor(e))
    } finally {
      if (lifecycle.finish(lease)) setLoading(false)
    }
  }, [user, account, query, accept, checkAccess])

  useEffect(() => {
    const lifecycle = search.current
    const timer = window.setTimeout(() => void load(), edited.current ? SEARCH_DEBOUNCE_MS : 0)
    return () => { window.clearTimeout(timer); lifecycle.invalidate() }
  }, [load])

  const pick = (item: StudioAsset) => {
    setSelection(prev => prev.some(a => a.id === item.id) ? prev.filter(a => a.id !== item.id) :
      count === 1 ? [item] : prev.length < count ? [...prev, item] : prev)
  }
  return <StudioDialog title="Mi biblioteca" caption="Archivos privados compatibles con esta publicación" wide onClose={onClose}
    footer={<>
      <button type="button" className={studioSecondary} onClick={onClose}>Cancelar</button>
      <button type="button" className={studioPrimary} disabled={!selection.length} onClick={() => onChoose(selection)}>
        <Check size={16} aria-hidden />{count === 1 ? 'Usar archivo' : 'Añadir' + (selection.length ? ' (' + selection.length + ')' : '')}
      </button>
    </>}>
    <div className="relative">
      <Search className="absolute left-3.5 top-3.5 text-slate-500" size={17} aria-hidden />
      <input autoFocus aria-label="Buscar por nombre de archivo" type="search" autoComplete="off" maxLength={150} placeholder="Buscar por nombre de archivo"
        className={studioField + ' !pl-10'} value={query} onChange={e => {
          edited.current = true
          search.current.invalidate()
          setQuery(e.target.value)
          setResults(undefined)
          setLoading(true)
          setError('')
        }} />
    </div>
    <div aria-busy={loading} className="mt-4 min-h-40">
      {results && results.assets.length > 0 && <div className="grid grid-cols-2 gap-3 min-[580px]:grid-cols-3 min-[760px]:grid-cols-4">
        {results.assets.map(a => {
          const index = selection.findIndex(b => b.id === a.id)
          const used = inUse.includes(a.url)
          const selected = index >= 0
          return <button key={a.id} type="button" disabled={used || (count > 1 && !selected && selection.length >= count)} aria-pressed={selected}
            className={'min-w-0 overflow-hidden rounded-xl border bg-white text-left transition-colors focus-visible:outline-emerald-600 disabled:opacity-60 motion-reduce:transition-none ' +
              (selected ? 'border-emerald-600 ring-1 ring-emerald-600' : 'border-slate-200 hover:border-emerald-500')}
            onClick={() => pick(a)} title={a.name + ' · ' + dateLabel(a.created_at)}>
            <div className="relative grid aspect-[1.42] place-items-center bg-slate-100 text-slate-400">
              {a.thumbnail ? <img className="absolute inset-0 size-full object-contain" alt="" loading="lazy" src={'data:image/jpeg;base64,' + a.thumbnail} /> :
                a.kind === 'video' ? <Clapperboard size={30} aria-hidden /> : <ImageIcon size={30} aria-hidden />}
              {(selected || used) && <span className="absolute right-2 top-2 grid h-6 min-w-6 place-items-center rounded-full bg-emerald-700 px-1.5 text-xs font-medium text-white shadow-sm">
                {used ? 'En uso' : count === 1 ? <Check size={15} aria-hidden /> : index + 1}
              </span>}
            </div>
            <div className="space-y-0.5 p-2.5">
              <p className="truncate text-[13px] font-medium">{a.name}</p>
              <p className="text-xs tabular-nums text-slate-500">{a.url.split('.').at(-1)?.toUpperCase()} · {a.size >= 1048576 ? (a.size / 1048576).toFixed(1) + ' MiB' : Math.ceil(a.size / 1024) + ' KiB'}</p>
            </div>
          </button>
        })}
      </div>}
      {loading && <div role="status" className="flex items-center justify-center gap-2 py-8 text-slate-600"><Spinner />Consultando archivos…</div>}
      {!loading && !error && results && results.assets.length === 0 && <div className="px-3 py-8 text-center">
        <Images size={26} aria-hidden className="mx-auto mb-3 text-emerald-700"/>
        <p className="font-medium">{query.trim() ? 'No hay archivos con ese nombre' : 'Aún no hay archivos compatibles'}</p>
        <p className="mt-1 text-[13px] text-slate-500">{query.trim() ? 'Prueba con otra palabra.' : 'Sube un archivo en Publicaciones o guarda un diseño desde Plantillas.'}</p>
      </div>}
      {error && <InlineError message={error} />}
      {!loading && (results?.has_more || error) && <button type="button" className={studioSecondary + ' mx-auto mt-4 flex'} onClick={() => void load(results?.assets.at(-1))}>
        {error ? 'Volver a intentar' : 'Ver más archivos'}
      </button>}
    </div>
  </StudioDialog>
}
