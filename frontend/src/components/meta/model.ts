export type Owner = { account: string; user: string }
export type Provider = 'social' | 'ads'
export type Platform = 'facebook' | 'instagram'
export type Format = 'text' | 'photo' | 'reel' | 'carousel' | 'story' | 'link'
export type ToolMode = 'read' | 'create' | 'change' | 'audience' | 'delete' | 'spend' | 'publish'
export type Section = 'social' | 'ads' | 'activity' | 'connections'

export interface Connection {
  provider: Provider
  connection_type: 'token' | 'oauth'
  generation: string
  can_write: boolean
  expires_at?: string
  connected_at: string
  updated_at: string
}

export type Page = {
  id: string
  name: string
  instagram_id: string
  instagram_username: string
  instagram_stories?: boolean
  tasks: string[]
}

export interface Post {
  platform: Platform
  page_id: string
  instagram_id: string
  format: Format
  text: string
  link: string
  alt_text: string
  media: string[]
}

export interface Report {
  id: string
  text: string
  created_at: string
  permalink: string
  media_type: string
  likes: number
  comments: number
}

export type Fields = Record<string, unknown>
export interface Schema {
  type?: string | string[]
  title?: string
  description?: string
  required?: string[]
  enum?: unknown[]
  const?: unknown
  default?: unknown
  format?: string
  properties?: Record<string, Schema>
  items?: Schema
  minimum?: number
  maximum?: number
  maxItems?: number
  minItems?: number
  maxLength?: number
  minLength?: number
  $ref?: string
  $defs?: Record<string, Schema>
  definitions?: Record<string, Schema>
  oneOf?: Schema[]
  anyOf?: Schema[]
  allOf?: Schema[]
  additionalProperties?: boolean | Schema
}

export type Tool = { name: string; title?: string; description: string; mode: ToolMode; inputSchema: Schema }
export type Catalog = { tools?: Tool[]; pages?: Page[] }
export type CatalogResult = { connection: Connection; catalog: Catalog }
export type AdResult = { data?: unknown; text?: string[] }
export type State = 'draft' | 'review' | 'scheduled' | 'queued' | 'running' | 'waiting' | 'completed' | 'failed' | 'unknown' | 'cancelled'
export interface Operation {
  id: string
  revision: number
  plan_id?: string
  provider: Provider
  action: string
  title: string
  mode: ToolMode
  state: State
  scheduled_at?: string
  awaiting_confirmation?: boolean
  approved_at?: string
  review_until?: string
  updated_at: string
  created_at: string
  feedback?: string
}

export interface OpList {
  operations: Operation[]
  has_more: boolean
}

export interface Overview extends OpList {
  account_id: string
  user_id: string
  can_publish: boolean
  ready: boolean
  social_ready: boolean
  social_configured_scope?: boolean
  media_ready?: boolean
  oauth: Record<Provider, boolean>
  callback?: string
  connections: Connection[]
}

export interface OperationData {
  generation?: string
  operation: Operation
  content: { post?: Post; arguments?: Fields; destination?: string }
  result?: AdResult | { id: string; platform: Platform }
}

export type Revision = { id: string; revision: number; dirty: boolean; title: string }
export type SocialDraft = Revision & {
  post: Post; schedule: string; scheduled: boolean; files: Record<string, string>
  // Local selection for the inactive format (carousel or single file).
  alternateMedia?: string[]
}
export type AdDraft = Revision & { name: string; raw: string; json: boolean; incomplete?: Record<string, string>; needsReview?: boolean }
export type SaveRequest = {
  id: string; revision: number; title: string; action: string; provider: Provider; review: boolean; generation?: string
  arguments?: Fields; post?: Post; scheduled_at?: string
}

export const providerLabels = { social: 'Facebook e Instagram', ads: 'Meta Ads' }
export const platformLabels = { facebook: 'Facebook', instagram: 'Instagram' }
export const formatLabels: Record<Format, string> = {
  text: 'Texto', link: 'Enlace', photo: 'Foto', reel: 'Reel', carousel: 'Carrusel', story: 'Historia',
}
export const formats: Record<Platform, Format[]> = {
  facebook: ['text', 'photo', 'link', 'reel'], instagram: ['photo', 'carousel', 'reel', 'story'],
}
export const statusLabels: Record<State, string> = {
  draft: 'Borrador', review: 'En revisión', scheduled: 'Programada', queued: 'En cola',
  running: 'En curso', waiting: 'Procesando', completed: 'Completada', failed: 'Falló',
  unknown: 'Sin confirmar', cancelled: 'Cancelada',
}
export const modeLabels: Record<ToolMode, string> = {
  read: 'Consulta', create: 'Creación', change: 'Modificación', spend: 'Puede implicar gasto',
  audience: 'Datos de público', delete: 'Eliminación', publish: 'Publicación',
}
export const confirmationPhrase: Partial<Record<ToolMode, string>> = {
  spend: 'AUTORIZAR GASTO', delete: 'ELIMINAR', audience: 'AUTORIZAR DATOS',
}
export const canEdit = (op: Operation) => op.state === 'draft' || op.state === 'review'
export const processing = (op: Operation) => ['queued', 'waiting', 'running'].includes(op.state)
export const canCancel = (op: Operation) => canEdit(op) || (!op.awaiting_confirmation && ['scheduled', 'queued', 'waiting'].includes(op.state))
// Timers over signed 32-bit range fire immediately in browsers. For
// campaigns months away, wake occasionally and recompute the deadline.
export const scheduleDelay = (expected: number, minimum: number, now = Date.now()) =>
  Math.min(2_147_483_640, Math.max(minimum, expected - now + 1000))

export const hasFiles = (format: Format) => format !== 'text' && format !== 'link'
export const textLimit = (platform: Platform) => platform === 'instagram' ? 2200 : 5000
export const count = (s: string) => Array.from(s).length
export const expired = (conn: Connection, now = Date.now()) => !!conn.expires_at && !(Date.parse(conn.expires_at) > now + 60_000)
export function approvedPage(p: Page | undefined) {
  return p?.tasks?.some(t => ['CREATE_CONTENT', 'MANAGE', 'PROFILE_PLUS_CREATE_CONTENT', 'PROFILE_PLUS_FULL_CONTROL'].includes(t)) ?? false
}
export function dateLabel(s?: string, full = false) {
  if (!s || !Number.isFinite(Date.parse(s))) return 'Sin fecha'
  return new Date(s).toLocaleString('es-PE', {
    day: 'numeric', month: 'short', year: full ? 'numeric' : undefined, hour: '2-digit', minute: '2-digit',
    timeZoneName: full ? 'short' : undefined,
  })
}
export function localDate(value?: string | Date) {
  if (!value) return ''
  const d = new Date(value)
  if (!Number.isFinite(d.getTime())) return ''
  return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}

export function emptyPost(platform: Platform = 'facebook'): Post {
  return { page_id: '', instagram_id: '', platform, format: formats[platform][0], text: '', alt_text: '', media: [], link: '' }
}

export function editPost(current: Post, patch: Partial<Post>, alternateMedia?: string[]): Pick<SocialDraft, 'post' | 'alternateMedia'> {
  const post = { ...current, ...patch }
  if ((current.format === 'carousel') === (post.format === 'carousel')) return { post }
  // Seed a new format with the first file, then restore each selection in its
  // own order. The inactive files stay outside the post sent for review.
  post.media = patch.media ?? alternateMedia ?? current.media.slice(0, 1)
  return { post, alternateMedia: current.format === 'carousel' || current.media.length ? current.media : undefined }
}

// One source of truth for review and save. Switching formats preserves
// dormant fields locally, but never submits a hidden caption, URL or photo.
export function cleanPost(post: Post): Post {
  return {
    platform: post.platform, format: post.format, page_id: post.page_id,
    instagram_id: post.platform === 'instagram' ? post.instagram_id : '',
    text: post.format === 'story' ? '' : post.text.trim(),
    alt_text: post.format === 'photo' ? post.alt_text.trim() : '',
    link: post.format === 'link' ? post.link.trim() : '',
    media: hasFiles(post.format) ? (post.media || []).slice(0, post.format === 'carousel' ? 20 : 1).map(s => s.trim()).filter(Boolean) : [],
  }
}

export function mediaId(url: string) {
  return url.match(/^asset:([a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12})\.(?:jpg|jpeg|png|mp4|mov)$/i)?.[1]
}
export function publicURL(url: string) {
  try {
    const value = new URL(url)
    const decoded = decodeURIComponent(url)
    return /^https:\/\//i.test(url) && url.length <= 4096 && value.hostname.length <= 253 &&
      /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/i.test(value.hostname) &&
      !value.port && !value.username && !value.password && !/[\s\\#]/.test(url) && !/[\r\n\t\\]/.test(decoded) &&
      !/\.(?:internal|local|localhost|test|lan|home|invalid|onion|arpa)$/i.test(value.hostname) &&
      !/(access_token|client_secret|appsecret_proof|api_key|authorization|refresh_token)\s*[:=]/i.test(decoded)
  } catch { return false }
}
export const video = (url: string) => /\.(?:mov|mp4)$/i.test(url.split('?', 1)[0])
export function postError(post: Post, pages: Page[], schedule: string, now = Date.now()) {
  const p = cleanPost(post)
  const page = pages.find(item => item.id === p.page_id)
  const ig = p.platform === 'instagram'
  if (!page || (ig && (!p.instagram_id || p.instagram_id !== page.instagram_id))) return 'Elige un destino autorizado para esta publicación.'
  if (!approvedPage(page)) return 'Tu acceso a esta página no permite publicar. Revisa tus permisos en Meta.'
  if (ig && p.format === 'story' && page.instagram_stories === false) return 'Las historias de Instagram requieren una cuenta comercial. Elige otra cuenta u otro formato.'
  if (p.format === 'text' && !p.text) return 'Escribe el texto que quieres publicar.'
  if (!formats[p.platform].includes(p.format)) return 'Elige un formato para esta red.'
  if (count(p.text) > textLimit(p.platform)) return 'Acorta el texto antes de continuar.'
  if (count(p.alt_text) > 1000) return 'La descripción de la imagen admite hasta 1000 caracteres.'
  if (p.format === 'link' && !publicURL(p.link)) return 'Añade un enlace público con HTTPS.'
  if (hasFiles(p.format) && p.media.length < (p.format === 'carousel' ? 2 : 1)) return p.format === 'carousel' ? 'Añade de 2 a 20 archivos al carrusel.' : 'Añade el archivo de la publicación.'
  if (p.format === 'carousel' && new Set(p.media).size !== p.media.length) return 'Hay un archivo repetido en el carrusel. Quita o cambia una de las copias.'
  for (const url of p.media) {
    if (!mediaId(url) && !publicURL(url)) return 'Usa un archivo del estudio o un enlace público con HTTPS.'
    if (p.format === 'reel' && !video(url)) return 'Los reels requieren un archivo MP4 o MOV.'
    if (p.format === 'photo' && video(url)) return 'Elige una imagen para este formato.'
    const path = url.split('?', 1)[0]
    if (!video(url) && !/\.jpe?g$/i.test(path) && (ig || !/\.png$/i.test(path))) {
      return ig ? 'Usa imágenes JPEG o vídeos MP4 o MOV en Instagram.' : 'Usa imágenes JPEG o PNG en Facebook.'
    }
  }
  if (schedule && (Date.parse(schedule) < now + 30_000 || localDate(schedule) !== schedule)) return 'Elige una hora futura para programar la publicación.'
  return ''
}

export function safeOAuthUrl(raw: string) {
  try {
    const url = new URL(raw)
    return url.origin === 'https://www.facebook.com' && !url.username && !url.password &&
      /^\/v\d+\.\d\/dialog\/oauth$/.test(url.pathname) && /^[\w-]{43}$/.test(url.searchParams.get('state') ?? '')
  } catch { return false }
}

export function incorporate(list: Operation[], fresh: Operation[], limit = 300) {
  const byID = new Map(list.map(row => [row.id, row]))
  for (const item of fresh) if ((byID.get(item.id)?.revision ?? 0) <= item.revision) byID.set(item.id, item)
  return [...byID.values()].sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at) || b.id.localeCompare(a.id)).slice(0, limit)
}

export function parseArguments(raw: string): Fields | undefined {
  try {
    const parsed = JSON.parse(raw, (key, value) => {
      if (['__proto__', 'constructor', 'prototype'].includes(key) || (typeof value === 'number' && (!Number.isFinite(value) || (Number.isInteger(value) && !Number.isSafeInteger(value))))) throw new Error()
      return value
    })
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) return parsed as Fields
  } catch { /* Show field-specific recovery in the editor. */ }
}
