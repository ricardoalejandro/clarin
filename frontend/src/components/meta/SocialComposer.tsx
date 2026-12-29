'use client'

import { useEffect, useRef, useState } from 'react'
import {
  ArrowDown, ArrowUp, ArrowUpRight, CalendarClock, Check, CircleDashed, Clapperboard, ExternalLink,
  Eye, FileImage, GalleryHorizontalEnd, Heart, ImageIcon, Images, Link2, Megaphone, MessageCircle, Plus, RefreshCw, Save, Type, Upload, X,
} from 'lucide-react'
import { InlineError, NetworkIcon, Picker, Spinner, field, iconButton, panel, subtle } from './Controls'
import {
  approvedPage, cleanPost, count, dateLabel, emptyPost, expired, formats, formatLabels, hasFiles, localDate, mediaId, platformLabels,
  postError, textLimit, video, type Format, type Owner, type Page, type Platform, type Post, type Report, type SaveRequest, type SocialDraft,
} from './model'
import { AssetPicker } from './AssetPicker'
import { captionWarning, closedReview, recoverReview, type SocialEditorDraft } from './postAdaptation'
import { PostPreview } from './PostPreview'
import { instagramPromotion, type Promotion } from './instagramPromotion'
import { PostInsights } from './PostInsights'
import { studioField, studioPrimary, studioQuiet, studioSecondary } from './StudioDialog'
import { publicationSpecs } from './mediaAdvice'
import { messageFor, type Studio } from './useStudio'

export function emptySocial(platform: Platform = 'facebook'): SocialDraft {
  return { id: crypto.randomUUID(), title: '', revision: 0, dirty: false, post: emptyPost(platform), files: {}, scheduled: false, schedule: '' }
}

const icons = { text: Type, photo: ImageIcon, link: Link2, reel: Clapperboard, carousel: GalleryHorizontalEnd, story: CircleDashed }
const fileName = (ref: string, files: Record<string, string>, i: number) =>
  files[ref] || (video(ref) ? 'Vídeo ' : 'Imagen ') + (i + 1) + ' · Archivo privado'

function MediaEditor({ owner, draft, studio, set, report }: {
  owner: Owner; draft: SocialDraft; studio: Studio; set: (patch: Partial<SocialDraft>) => void; report: (error: string) => void
}) {
  const input = useRef<HTMLInputElement>(null)
  const [library, setLibrary] = useState(false)
  const [progress, setProgress] = useState('')
  const { post: p } = draft
  const multi = p.format === 'carousel'
  const rows = p.media.length ? p.media.slice(0, multi ? 20 : 1) : ['']
  const present = rows.filter(Boolean).length
  const canUpload = !!studio.overview?.media_ready && studio.overview.can_publish
  const jpeg = '.jpg,.jpeg'
  const photos = p.platform === 'instagram' ? jpeg : jpeg + ',.png'
  const accept = p.format === 'photo' ? photos : p.format === 'reel' ? '.mp4,.mov' : photos + ',.mp4,.mov'
  const change = (media: string[]) => set({ post: { ...p, media } })
  const modify = (i: number, diff: number) => {
    const next = [...p.media]
    if (diff) [next[i], next[i+diff]] = [next[i+diff], next[i]]
    else if (multi) next.splice(i, 1)
    else next[i] = ''
    change(next)
  }
  const upload = async (files: File[]) => {
    const remaining = multi ? 20 - present : 1
    if (files.length > remaining) { report('Añade hasta ' + remaining + ' archivos más.'); return }
    for (const file of files) {
      const ext = '.' + file.name.split('.').pop()?.toLowerCase()
      const max = ['.mov', '.mp4'].includes(ext) ? 50 : 8
      if (!accept.split(',').includes(ext) || !file.size || file.size > max * 1024 * 1024) {
        report('Revisa el formato y tamaño de «' + file.name + '». El límite es de ' + max + ' MiB.'); return
      }
    }
    let media = multi ? p.media.filter(Boolean) : []
    const names = { ...draft.files }
    try {
      for (let i = 0; i < files.length; i++) {
        setProgress('Subiendo ' + (i + 1) + ' de ' + files.length)
        const data = new FormData()
        data.set('file', files[i])
        const { asset } = await studio.request<{asset: { name: string; url: string }}>('upload', '/assets', data)
        if (!mediaId(asset.url)) throw new Error('No se pudo identificar el archivo subido.')
        media = multi ? [...media, asset.url] : [asset.url, ...p.media.slice(1)]
        names[asset.url] = asset.name
        set({ post: { ...p, media }, files: { ...names } })
      }
    } catch (e) { report(messageFor(e)) }
    finally { setProgress('') }
  }
  return <div className="space-y-2">
    <div className="flex flex-wrap items-center justify-between gap-1">
      <span className={field}>{multi ? 'Archivos del carrusel · ' + present + ' / 20' : 'Archivo'}</span>
      {canUpload && <div className="flex flex-wrap items-center gap-0.5">
        <button type="button" className={studioQuiet + ' !px-2 !text-[13px]'} disabled={!!progress || (multi && present >= 20)}
          onClick={() => setLibrary(true)} aria-haspopup="dialog"><Images size={16} aria-hidden />Mi biblioteca</button>
        {library && <AssetPicker checkAccess={studio.checkAccess} owner={owner} accept={accept} count={multi ? 20 - present : 1} inUse={multi ? p.media : []} onClose={() => setLibrary(false)}
          onChoose={items => {
            const names = { ...draft.files }
            for (const item of items) names[item.url] = item.name
            const refs = items.map(item => item.url)
            const media = multi ? [...p.media.filter(Boolean), ...refs] : [...refs, ...p.media.slice(1)]
            set({ post: { ...p, media }, files: names })
            setLibrary(false)
          }} />}
        <input ref={input} aria-label="Archivo para Meta" hidden type="file" accept={accept} multiple={multi} onChange={e => {
          const list = Array.from(e.target.files || []); e.target.value = ''
          if (list.length) void upload(list)
        }} />
        <button type="button" className={studioQuiet + ' !px-2 !text-[13px] !text-emerald-800'} disabled={!!progress || (multi && present >= 20)}
          onClick={() => input.current?.click()}>{progress ? <><Spinner />{progress}</> : <><Upload size={15} aria-hidden />{!multi && present ? 'Reemplazar' : 'Subir archivo'}</>}</button>
      </div>}
    </div>
    {rows.map((ref, i) => <div className="flex items-center gap-0.5" key={i}>
      {mediaId(ref) ? <div className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-xl bg-slate-50 px-3 text-[13px] text-slate-700">
        <FileImage size={15} className="shrink-0" aria-hidden /><span className="truncate">{fileName(ref, draft.files, i)}</span>
      </div> : <input aria-label={'URL de archivo ' + (i + 1)} type="url" autoComplete="off" spellCheck={false} className={studioField + ' flex-1'} value={ref}
        placeholder="https://…" onChange={event => { const next = [...p.media]; next[i] = event.target.value; change(next) }} />}
      {multi && rows.length > 1 && <>
        <button type="button" className={iconButton + ' !w-9'} onClick={() => modify(i,-1)} disabled={i === 0} aria-label={'Subir posición del archivo ' + (i + 1)}><ArrowUp size={15} /></button>
        <button type="button" className={iconButton + ' !w-9'} onClick={() => modify(i,1)} disabled={i === rows.length - 1} aria-label={'Bajar posición del archivo ' + (i + 1)}><ArrowDown size={15} /></button>
      </>}
      {(ref || rows.length > 1) && <button type="button" className={iconButton + ' !w-9'} onClick={() => modify(i,0)} aria-label={'Quitar archivo ' + (i + 1)}><X size={16} /></button>}
    </div>)}
    <p className="text-xs leading-[1.55] text-slate-500">{canUpload ? 'Sube un archivo o pega una URL pública HTTPS.' : 'Pega una URL pública HTTPS.'} {accept.replaceAll('.', '').replaceAll(',', ' · ').toUpperCase()}
      {canUpload && ' · Fotos hasta 8 MiB y 16 MP. Vídeos H.264 o HEVC hasta 50 MiB.'}</p>
    {publicationSpecs(p) && <p className="text-xs leading-5 text-slate-600">{publicationSpecs(p)}</p>}
    {canUpload && rows.some(url => mediaId(url)) && <p className="text-xs leading-5 text-slate-600">Quitar el archivo del borrador lo conserva en el almacenamiento de la cuenta.</p>}
    {multi && rows.length < 20 && <button type="button" disabled={!rows.at(-1)?.trim()} className={studioQuiet + ' !px-0 !text-[13px]'} onClick={() => change([...p.media, ''])}><Plus size={15} />Añadir otro enlace</button>}
    {p.format === 'photo' && <label className={field}>Texto alternativo
      <input className={studioField + ' mt-1'} placeholder="Describe la imagen para lectores de pantalla" maxLength={1000} value={p.alt_text}
        onChange={e => set({ post: { ...p, alt_text: e.target.value } })} /></label>}
  </div>
}

function Recent({ page, platform, studio, generation, prepare }: {
  page: Page; platform: Platform; studio: Studio; generation: string; prepare?: (next: Promotion) => void
}) {
  const instagram = platform === 'instagram' ? page.instagram_id : ''
  const [feed, setFeed] = useState<{ instagram: string; rows: Report[] }>()
  const rows = feed?.instagram === instagram ? feed.rows : undefined
  const [expanded, setExpanded] = useState('')
  const [error, setError] = useState('')
  const ads = studio.overview?.connections.find(c => c.provider === 'ads')
  const canBoost = !!(instagram && rows?.length && studio.overview?.can_publish && ads?.can_write)
  // The current catalog is fetched from Clarín only after the user opens the
  // Instagram feed. Opening the composer never waits for advertising tools.
  useEffect(() => { if (canBoost) studio.ensureCatalog(ads) }, [canBoost, ads, studio.ensureCatalog])
  const loading = studio.busy.has('recent')
  const read = async () => {
    setError('')
    setExpanded('')
    try {
      const res = await studio.request<{posts: Report[]}>('recent', '/recent', { generation, platform, page_id: page.id, instagram_id: instagram })
      setFeed({ instagram, rows: res.posts || [] })
    } catch (e) { setError(messageFor(e)) }
  }
  return <div className="min-w-0">
    <button type="button" disabled={loading} onClick={read} className={studioSecondary + ' w-full !text-[13px]'}>
      {loading ? <Spinner /> : <RefreshCw size={14} aria-hidden />}{rows ? 'Actualizar publicaciones' : 'Ver publicaciones recientes'}
    </button>
    <InlineError message={error} />
    {rows && <div className="mt-2 divide-y divide-slate-100 rounded-xl border border-slate-200 bg-white px-4">
      {!rows.length && <p className={subtle + ' py-3'}>Meta no devolvió publicaciones recientes.</p>}
      {rows.map(row => {
        const promotion = instagramPromotion(row, ads, studio.catalogs.ads, canBoost)
        let link = ''
        try {
          const parsed = new URL(row.permalink)
          if (parsed.protocol === 'https:' && !parsed.username && !parsed.password && /(^|\.)(instagram|facebook)\.com$/.test(parsed.hostname)) link = parsed.href
        } catch {}
        return <div className="py-3" key={row.id}>
          <p className="line-clamp-2 text-[13px] leading-5 text-slate-700 [overflow-wrap:anywhere]">{row.text || row.media_type || 'Publicación'}</p>
          <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-slate-500">
            <span className="mr-auto">{dateLabel(row.created_at)}</span>
            <Heart size={13} aria-label="Me gusta" />{row.likes}<MessageCircle size={13} aria-label="Comentarios" />{row.comments}
            {link && <a className="rounded p-2 text-emerald-700 hover:bg-emerald-50" aria-label="Abrir publicación" href={link} target="_blank" rel="noopener noreferrer"><ExternalLink size={14} /></a>}
          </div>
          <PostInsights studio={studio} page={page} generation={generation} platform={platform} post={row}
            action={promotion && <button type="button" disabled={!prepare || loading} onClick={() => prepare?.(promotion)}
              className="inline-flex min-h-10 items-center gap-1.5 rounded-lg px-2 text-xs font-medium text-blue-800 hover:bg-blue-50 disabled:opacity-60">
              <Megaphone size={14} aria-hidden />Preparar promoción
            </button>}
            expanded={expanded === row.id} toggle={() => setExpanded(v => v === row.id ? '' : row.id)} />
        </div>
      })}
    </div>}
  </div>
}

type Props = {
  owner: Owner; studio: Studio; draft: SocialEditorDraft; edit: (next: SocialEditorDraft) => void
  prepare?: (next: Promotion) => void
  submit: (req: SaveRequest) => Promise<void>; connect: () => void; create: () => void
}
export function SocialComposer({ owner, studio, draft, edit, submit, connect, create, prepare }: Props) {
  const [error, setError] = useState('')
  const [more, setMore] = useState(false)
  const [showPreview, setShowPreview] = useState(false)
  const preview = useRef<HTMLDivElement>(null)
  const editor = useRef<HTMLElement>(null)
  const destination = useRef<HTMLDivElement>(null)
  const info = studio.overview!
  const conn = info.connections.find(item => item.provider === 'social')
  const catalog = studio.catalogs.social
  const copy = draft.adaptation
  const closed = closedReview(draft, info)
  const staleDestination = copy && copy.generation !== conn?.generation
  const pages = !copy ? catalog?.catalog.pages || [] :
    catalog && catalog.connection.generation === conn?.generation && catalog.connection.can_write && !expired(catalog.connection) ?
      catalog.catalog.pages?.filter(approvedPage) || [] : []
  const connected = conn && !expired(conn)
  const canPost = connected && conn.can_write && info.can_publish
  const p = closed || staleDestination ? { ...draft.post, page_id: '', instagram_id: '' } : draft.post
  const copied = !!copy && draft.revision === 0
  const warning = copy ? captionWarning(p) : ''
  const alternatives = copied && copy?.to === p.platform && ['photo', 'reel'].includes(p.format) ? copy.alternatives : []
  const ig = p.platform === 'instagram'
  const page = pages.find(item => item.id === p.page_id && (!ig || item.instagram_id === p.instagram_id))
  const storiesUnavailable = ig && page?.instagram_stories === false
  const blockedStory = storiesUnavailable && p.format === 'story'
  const available = pages.filter(item => !ig || item.instagram_id)
  const saving = studio.busy.has('save')
  const locked = saving || studio.busy.has('upload')
  const loading = studio.busy.has('catalog:social')
  const limit = textLimit(p.platform)
  const length = count(p.text)
  const set = (patch: Partial<SocialEditorDraft>) => {
    setError('')
    edit({ ...draft, ...patch, dirty: true })
  }
  const post = (patch: Partial<Post>) => set({ post: { ...p, ...patch } })
  const setPlatform = (network: Platform) => {
    if (network === p.platform) return
    const same = copy ? undefined : pages.find(item => item.id === p.page_id && (network === 'facebook' || !!item.instagram_id))
    post({
      platform: network, format: formats[network].includes(p.format) ? p.format : formats[network][0],
      page_id: same?.id || '', instagram_id: network === 'instagram' && same ? same.instagram_id : '',
    })
  }
  const choosePage = (id: string) => {
    const chosen = available.find(item => item.id === id)
    if (!chosen || !conn) return
    set({ post: { ...p, page_id: id, instagram_id: ig ? chosen.instagram_id : '' },
      adaptation: copy && { ...copy, generation: conn.generation } })
  }
  const save = async (review: boolean) => {
    if (closed) return
    setError('')
    if (draft.scheduled && !draft.schedule) { setError('Completa la fecha y la hora o desactiva la programación.'); return }
    if (review) {
      const message = postError(p, pages, draft.schedule) || warning
      if (message) { setError(message); return }
    }
    if (draft.schedule && !Number.isFinite(Date.parse(draft.schedule))) { setError('Revisa la fecha y la hora.'); return }
    const clean = cleanPost(p)
    const title = draft.title.trim() || Array.from(clean.text.split('\n')[0]).slice(0, 70).join('') || formatLabels[p.format] + ' en ' + platformLabels[p.platform]
    try {
      await submit({ provider: 'social', id: draft.id, revision: draft.revision, action: 'publish', title,
        post: clean, generation: review || !copy ? conn?.generation : undefined,
        scheduled_at: draft.schedule ? new Date(draft.schedule).toISOString() : undefined, review })
    } catch (e) { setError(messageFor(e)) }
  }

  useEffect(() => { setError(''); setShowPreview(false); setMore(false) }, [draft.id])
  useEffect(() => {
    if (!copied) return
    const frame = requestAnimationFrame(() => destination.current?.querySelector('button')?.focus({ preventScroll: true }))
    return () => cancelAnimationFrame(frame)
  }, [copied, draft.id])
  return <div className="grid items-start gap-4 [@container(min-width:810px)]:grid-cols-[minmax(0,1.24fr)_minmax(330px,1fr)]">
    <section ref={editor} className={panel + ' overflow-hidden'}>
      <div className="flex min-h-[69px] flex-wrap items-center justify-between gap-2 border-b border-slate-100 px-4 py-3 sm:px-5">
        <div>
          <h2 className="font-semibold tracking-tight text-slate-900">{draft.revision ? 'Editar publicación' : 'Crear publicación'}</h2>
          {draft.revision > 0 && <p className="mt-0.5 flex items-center gap-1 text-xs text-slate-500">{draft.dirty ? 'Cambios sin guardar' : closed ? 'Revisión cerrada' : <><Check size={13} className="text-emerald-700" />Guardado en Clarín</>}</p>}
        </div>
        <div className="flex items-center gap-1">
          <button type="button" aria-label="Ver vista previa" className={iconButton + ' [@container(min-width:810px)]:hidden'} onClick={() => {
            setShowPreview(true)
            requestAnimationFrame(() => preview.current?.scrollIntoView({ block: 'start' }))
          }}><Eye size={18} /></button>
          {(draft.revision > 0 || draft.dirty) && <button type="button" className={studioQuiet + ' !px-2 !text-[13px]'} disabled={locked} onClick={create}><Plus size={16} />Nueva</button>}
        </div>
      </div>
      <fieldset disabled={locked || closed} className="min-w-0 space-y-4 p-4 sm:p-5">
        <div className="grid grid-cols-2 gap-2" role="group" aria-label="Red social">
          {(['facebook','instagram'] as const).map(network => <button type="button" key={network} aria-pressed={p.platform === network}
            onClick={() => setPlatform(network)} className={'flex min-h-11 items-center justify-center gap-2 rounded-xl border px-1 text-[13px] font-medium transition-colors motion-reduce:transition-none ' +
              (p.platform === network ? 'border-emerald-500 bg-emerald-50/70 text-emerald-900' : 'border-slate-200 text-slate-600 hover:bg-slate-50')}>
            <NetworkIcon platform={network} small />{platformLabels[network]}
          </button>)}
        </div>
        {!closed && copy && (copied || staleDestination) && <div className="space-y-1 rounded-xl bg-slate-50 px-3 py-2.5 text-[13px] leading-5 text-slate-600">
          <div role="status" className="space-y-1">
            <p className="flex items-center gap-2 font-medium text-slate-800"><NetworkIcon platform={copy.from} small />
              {copy.from === p.platform ? 'Copia de ' : 'Adaptada desde '}{platformLabels[copy.from]}
            </p>
            {staleDestination && <p>La conexión cambió. Elige de nuevo el destino.</p>}
            {!staleDestination && !page && <p>Elige el destino de esta copia.</p>}
            {copy.to === p.platform && copy.notes.map(note => <p key={note}>{note}</p>)}
            {hasFiles(p.format) && !p.media.some(Boolean) && <p>{p.format === 'photo' && ig ? 'Añade una imagen JPEG o elige otro formato.' : 'Añade un archivo compatible con este formato.'}</p>}
          </div>
          {alternatives.length > 0 && <label className={field + ' pt-1'}>Archivo del carrusel
            <select aria-label="Archivo del carrusel" className={studioField + ' mt-1'} value={alternatives.find(item => item.url === p.media[0])?.position || ''}
              onChange={e => {
                const item = alternatives.find(row => row.position === Number(e.target.value))
                if (item) post({ media: [item.url], format: video(item.url) ? 'reel' : 'photo', alt_text: '' })
              }}>
              <option value="" disabled>Elegir archivo</option>
              {alternatives.map(item => <option key={item.position} value={item.position}>
                {item.position} · {video(item.url) ? 'Vídeo para reel' : 'Foto'}
              </option>)}
            </select>
          </label>}
        </div>}
        <div ref={destination}>
          <p className={field + ' mb-1.5'}>Publicar en</p>
          {connected && available.length > 0 ? <Picker title="Elegir destino" value={page?.id || ''} placeholder={ig ? 'Elegir cuenta de Instagram' : 'Elegir página de Facebook'}
            options={available.map(item => ({ value: item.id, label: ig ? '@' + (item.instagram_username || item.instagram_id) : item.name,
              hint: ig ? item.name : item.id, icon: <NetworkIcon platform={p.platform} /> }))} onChange={choosePage} /> :
            <button type="button" onClick={connect} disabled={loading} className={studioField + ' flex items-center gap-2 !text-[13px] !text-emerald-800 hover:border-emerald-300'}>
              {loading ? <><Spinner />Consultando páginas</> : <>{conn ? 'Revisar conexión de ' + platformLabels[p.platform] : 'Conectar ' + platformLabels[p.platform]}<ArrowUpRight className="ml-auto" size={16} /></>}
            </button>}
          {connected && !available.length && !loading && <p className={subtle + ' mt-1.5'}>{ig ? 'Vincula una cuenta profesional a una página de Facebook.' : 'Actualiza tus páginas y permisos en Conexiones.'}</p>}
        </div>
        <div>
          <p className={field + ' mb-1.5'}>Formato</p>
          <div className="flex flex-wrap gap-1.5" role="group" aria-label="Formato">
            {formats[p.platform].map((format: Format) => {
              const Glyph = icons[format]
              const unavailable = format === 'story' && storiesUnavailable
              return <button type="button" key={format} aria-pressed={p.format === format} onClick={() => post({ format })}
                disabled={unavailable} aria-describedby={unavailable ? 'meta-story-access' : undefined}
                className={'inline-flex min-h-11 items-center gap-1.5 rounded-full border px-3 text-[13px] font-medium transition-colors motion-reduce:transition-none disabled:cursor-not-allowed disabled:border-slate-200 disabled:bg-slate-100 disabled:text-slate-500 ' +
                  (p.format === format ? 'border-slate-800 bg-slate-800 text-white' : 'border-slate-200 text-slate-600 hover:bg-slate-50')}>
                <Glyph size={15} aria-hidden />{formatLabels[format]}</button>
            })}
          </div>
          {storiesUnavailable && <p id="meta-story-access" role="status" className={'mt-2 text-xs leading-5 ' + (blockedStory ? 'text-amber-800' : 'text-slate-600')}>
            Las historias de Instagram requieren una cuenta comercial.{blockedStory && ' Elige otra cuenta u otro formato para continuar.'}
          </p>}
        </div>
        {p.format !== 'story' && <div className="relative rounded-xl border border-slate-200 bg-white focus-within:border-emerald-600 focus-within:ring-2 focus-within:ring-emerald-600/10">
          <textarea value={p.text} aria-label="Texto de la publicación" rows={5} placeholder="¿Qué quieres compartir?" aria-describedby="meta-length"
            className="block max-h-80 min-h-28 w-full resize-y rounded-xl bg-transparent p-3 text-sm leading-6 text-slate-800 outline-none placeholder:text-slate-400"
            onChange={e => post({ text: e.target.value })} />
          <div id="meta-length" className={'px-3 pb-2.5 text-right text-xs tabular-nums ' + (length > limit ? 'text-rose-700' : 'text-slate-500')}>{length.toLocaleString('es-PE')} / {limit.toLocaleString('es-PE')}</div>
          {warning && <p className="px-3 pb-2.5 text-xs leading-5 text-amber-800">{warning}</p>}
        </div>}
        {p.format === 'link' && <label className={field}>Enlace de destino<input type="url" className={studioField + ' mt-1'} placeholder="https://…" value={p.link} onChange={e => post({ link: e.target.value })} /></label>}
        {hasFiles(p.format) && <MediaEditor owner={owner} draft={draft} studio={studio} set={set} report={setError} />}
        <div className="border-t border-slate-100 pt-2">
          <label className="flex min-h-11 cursor-pointer items-center gap-2.5 text-[13px] font-medium text-slate-800">
            <CalendarClock size={17} className="text-slate-500" aria-hidden />Programar publicación
            <input type="checkbox" role="switch" className="peer sr-only" checked={draft.scheduled}
              onChange={e => set({ scheduled: e.target.checked, schedule: e.target.checked ? localDate(new Date(Date.now() + 3600000)) : '' })} />
            <span aria-hidden className="ml-auto h-6 w-10 rounded-full bg-slate-200 p-[3px] after:block after:size-[18px] after:rounded-full after:bg-white after:shadow-sm after:transition-transform peer-checked:bg-emerald-700 peer-checked:after:translate-x-4 peer-focus-visible:ring-2 peer-focus-visible:ring-emerald-500 peer-focus-visible:ring-offset-2 motion-reduce:after:transition-none" />
          </label>
          {draft.scheduled && <div className="space-y-1.5">
            <input aria-label="Fecha y hora de publicación" type="datetime-local" className={studioField + ' max-w-full'} value={draft.schedule} onChange={e => set({ schedule: e.target.value })} />
            <p className={subtle}>Hora local · {Intl.DateTimeFormat().resolvedOptions().timeZone}</p>
          </div>}
          <button type="button" className="min-h-10 max-w-full truncate text-left text-[13px] font-medium text-emerald-800" aria-expanded={more} onClick={() => setMore(v => !v)}>
            {more ? 'Ocultar título interno' : draft.title || 'Añadir título interno'}</button>
          {more && <label className={field}>Título en Clarín<input value={draft.title} className={studioField + ' mt-1'} maxLength={120} onChange={e => set({ title: e.target.value })} placeholder="Para identificar la publicación" /></label>}
        </div>
        {!closed && <InlineError message={error} />}
      </fieldset>
      {closed ? <div className="flex flex-wrap items-center justify-end gap-3 border-t border-amber-100 bg-amber-50 p-4 sm:px-5">
        <p role="status" className="min-w-0 flex-1 basis-60 text-[13px] leading-5 text-amber-900">
          Se cerró la revisión anterior. Puedes conservar el contenido y tus cambios en una copia sin destino ni programación.
        </p>
        <button type="button" className={studioPrimary} disabled={locked} onClick={() => edit(recoverReview(draft))}>Continuar en una copia</button>
      </div> : <div className="flex flex-wrap items-center justify-end gap-2 border-t border-slate-100 p-3 sm:px-5">
        <button type="button" className={studioQuiet + ' !text-[13px]'} disabled={!info.ready || locked} onClick={() => void save(false)}>
          <Save size={15} aria-hidden />Guardar borrador</button>
        {canPost ? <button type="button" className={studioPrimary} disabled={locked || blockedStory}
          aria-describedby={blockedStory ? 'meta-story-access' : undefined} onClick={() => void save(true)}>
          {saving ? <Spinner /> : <Eye size={16} aria-hidden />}Revisar</button> :
          <button type="button" className={studioSecondary + ' !text-[13px]'} disabled={locked} onClick={connect}>{connected ? 'Revisar permisos' : 'Conectar'}<ArrowUpRight size={15} /></button>}
      </div>}
    </section>
    <aside ref={preview} className={panel + ' scroll-mt-4 overflow-hidden ' + (showPreview ? '' : 'hidden [@container(min-width:810px)]:block')}>
      <div className="flex min-h-[69px] items-center justify-between gap-2 border-b border-slate-100 px-4 sm:px-5">
        <h2 className="text-sm font-semibold text-slate-800">Vista previa</h2>
        <span className="text-xs text-slate-500">{formatLabels[p.format]} · {platformLabels[p.platform]}</span>
      </div>
      <div className="space-y-5 bg-gradient-to-b from-slate-50/50 to-slate-50 px-3 pb-5 pt-6 sm:px-5">
        <PostPreview post={p} page={page} owner={owner} />
        <p className="mx-auto max-w-xs text-center text-xs leading-5 text-slate-500">{draft.schedule ? 'Programación prevista · ' + dateLabel(draft.schedule, true) : 'El aspecto final puede variar según el dispositivo.'}</p>
        {page && connected && <Recent prepare={prepare} key={p.platform + page.id + conn.generation} page={page} platform={p.platform} generation={conn.generation} studio={studio} />}
        <button type="button" className={studioSecondary + ' w-full [@container(min-width:810px)]:hidden'} onClick={() => { setShowPreview(false); editor.current?.scrollIntoView({ block: 'start' }) }}>Volver al editor</button>
      </div>
    </aside>
  </div>
}
