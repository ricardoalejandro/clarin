'use client'

import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { ChatInboxSession } from '@/components/chat/chatInboxSession'
import { mediaId, type Overview } from '@/components/meta/model'
import { studioHeaders } from '@/components/meta/useStudio'
import { api, getOnlineSessionTiming } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { withDocumentRequestDeadline } from '@/lib/documents/documentRequest'
import {
  canSaveStudioImage, fitsStudioImage, prepareStudioImage, studioImageFormats, type StudioIdentity, type StudioImageFormat, type StudioImageOwner,
} from '@/lib/documents/studioImage'
import type { DocumentTemplate } from '@/types/document'

type Prepared = Awaited<ReturnType<typeof prepareStudioImage>>
type Picture = Prepared & { url: string; format: StudioImageFormat }
type Review =
  | { stage: 'preparing' }
  | { stage: 'formatting'; format: StudioImageFormat }
  | { stage: 'checking' | 'ready' | 'saving' | 'saved'; image: Picture }
  | { stage: 'error'; message: string }
type Receipt = { success: boolean; asset?: { id: string; url: string; kind: string; size: number } }

function current(owner: StudioImageOwner) {
  if (owner.scope !== getAuthScope() || isAuthIdentityChanging(owner.scope)) return false
  const session = getOnlineSessionTiming()?.session
  return !session || (session.account_id === owner.account && session.scope === owner.sessionScope)
}

const unconfirmed = 'No se confirmó la carga. Revisa la biblioteca privada antes de volver a guardar la imagen.'

function saveFailure(status?: number) {
  if (status === 401 || status === 403) return 'Revisa la sesión y los permisos de Estudio Meta antes de guardar.'
  if (status === 507) return 'La cuenta no tiene espacio suficiente. Libera espacio antes de volver a guardar.'
  if (status === 429) return 'Hay varias cargas en curso. Espera unos segundos antes de volver a guardar.'
  if (status === 413 || status === 422) return 'El estudio no aceptó esta imagen. Revisa las dimensiones y el tamaño.'
  if (status === 503) return 'La biblioteca privada no está disponible en este momento.'
  return unconfirmed
}

export function useStudioImage(template: DocumentTemplate) {
  const { id, account_id, scope, sessionScope } = useContext(ChatInboxSession) || {}
  const owner = useMemo<StudioImageOwner | null>(() => {
    if (!scope || !sessionScope || !id || !account_id || template.account_id !== account_id) return null
    return { account: account_id, user: id, scope, sessionScope }
  }, [id, account_id, scope, sessionScope, template.account_id])
  const [granted, setGranted] = useState<StudioImageOwner | null>(null)
  const [review, setReview] = useState<Review | null>(null)
  const request = useRef<AbortController | null>(null)
  const original = useRef<Prepared | null>(null)
  const visible = useRef<Picture | null>(null)
  const uploading = useRef(false)
  const clearPreview = useCallback(() => {
    request.current?.abort()
    request.current = null
    if (visible.current) URL.revokeObjectURL(visible.current.url)
    visible.current = null
  }, [])
  const release = useCallback(() => {
    clearPreview()
    original.current = null
    uploading.current = false
  }, [clearPreview])

  // The dashboard owns the identity, but permissions can change independently.
  // Never request the Meta overview just to display a template preview.
  useEffect(() => {
    setGranted(null)
    setReview(null)
    if (!owner || !current(owner)) return
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(15_000)])
    void api<StudioIdentity>('/api/me', { authMode: 'passive', cache: 'no-store', signal }).then(response => {
      if (response.success && !signal.aborted && current(owner) && canSaveStudioImage(owner, response.data)) setGranted(owner)
    }).catch(() => { /* Una vista previa local sigue disponible si falla la consulta de permisos. */ })
    return () => { controller.abort(); release() }
  }, [owner, template, release])

  const available = !!owner && granted === owner && current(owner)
  // A browser session can change while the same component is mounted.
  // Drop its private raster immediately, even before the route unmounts.
  const accepts = (controller: AbortController) => {
    if (request.current !== controller) return false
    if (owner && current(owner)) return true
    release()
    setGranted(null)
    setReview(null)
    return false
  }
  const cancel = () => {
    if (uploading.current) return
    release()
    setReview(null)
  }
  const show = (file: Prepared, format: StudioImageFormat) => {
    const image = { ...file, format, url: URL.createObjectURL(file.blob) }
    visible.current = image
    setReview({ stage: 'checking', image })
  }

  const prepare = async () => {
    if (!owner || !available || !current(owner) || request.current || review) return
    const controller = new AbortController()
    request.current = controller
    setReview({ stage: 'preparing' })
    let reason = 'No se pudo verificar la biblioteca privada. Comprueba la conexión y los permisos de Estudio Meta.'
    try {
      const image = await withDocumentRequestDeadline(async signal => {
        const response = await api<Overview>('/api/meta', { headers: studioHeaders(owner), signal, cache: 'no-store' })
        const data = response.data
        if (!response.success || !current(owner) || data?.account_id !== owner.account || data.user_id !== owner.user || !data.can_publish) return
        if (!data.media_ready || !data.ready) {
          reason = 'La biblioteca privada aún no está disponible. Revisa la configuración de Estudio Meta.'
          return
        }
        reason = 'No se pudo generar el JPEG. Revisa las imágenes y el tamaño del diseño.'
        return prepareStudioImage(template, signal)
      }, controller.signal)
      if (!accepts(controller)) return
      if (!image) { setReview({ stage: 'error', message: reason }); return }
      original.current = image
      show(image, 'original')
    } catch {
      if (accepts(controller)) setReview({ stage: 'error', message: reason })
    } finally {
      if (request.current === controller) request.current = null
    }
  }

  const changeFormat = async (format: StudioImageFormat) => {
    if (!owner || !available || !current(owner) || !original.current || uploading.current || !review) return
    if (review.stage !== 'checking' && review.stage !== 'ready' && review.stage !== 'formatting') return
    if ((review.stage === 'formatting' ? review.format : review.image.format) === format) return
    clearPreview()
    const controller = new AbortController()
    request.current = controller
    setReview({ stage: 'formatting', format })
    try {
      const file = format === 'original' ? original.current :
        await withDocumentRequestDeadline(signal => prepareStudioImage(template, signal, format), controller.signal)
      if (accepts(controller)) show(file, format)
    } catch {
      if (accepts(controller)) {
        release()
        setReview({ stage: 'error', message: 'No se pudo preparar este formato. Vuelve a la vista previa para intentarlo de nuevo.' })
      }
    } finally {
      if (request.current === controller) request.current = null
    }
  }

  const decoded = (image: Picture, width: number, height: number) => {
    if (review?.stage !== 'checking' || image !== visible.current) return
    if (!owner || !current(owner)) {
      release()
      setGranted(null)
      setReview(null)
      return
    }
    const frame = studioImageFormats[image.format].frame
    const matches = frame ? width === frame.width && height === frame.height :
      Math.abs(image.width - width) <= 1 && Math.abs(image.height - height) <= 1
    if (!fitsStudioImage(width, height) || !matches) {
      release()
      setReview({ stage: 'error', message: 'No se pudo comprobar el JPEG. Vuelve a preparar la imagen.' })
      return
    }
    const checked = { ...image, width, height }
    visible.current = checked
    setReview({ stage: 'ready', image: checked })
  }

  const save = async () => {
    if (!owner || !available || !current(owner) || review?.stage !== 'ready' || request.current || visible.current !== review.image) return
    const { image } = review
    uploading.current = true
    original.current = null
    const controller = new AbortController()
    request.current = controller
    setReview({ stage: 'saving', image })
    const data = new FormData()
    data.set('file', image.blob, image.name)
    try {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(120_000)])
      // The review may remain open across a session change. Verify the actor
      // before sending any bytes and do not replay this non-idempotent POST.
      const actor = await api<StudioIdentity>('/api/me', { authMode: 'active', signal, cache: 'no-store' })
      if (!accepts(controller)) return
      if (signal.aborted || !actor.success || !canSaveStudioImage(owner, actor.data)) {
        setReview({ stage: 'error', message: 'No se pudo verificar la sesión y los permisos. No se envió la imagen.' })
        return
      }
      const response = await api<Receipt>('/api/meta/assets', {
        method: 'POST', headers: studioHeaders(owner), body: data, cache: 'no-store', authMode: 'passive', signal,
      })
      if (!accepts(controller)) return
      const asset = response.data?.asset
      if (response.success && response.data?.success && asset?.kind === 'image' && asset.size === image.blob.size
        && asset.id && asset.url && mediaId(asset.url) === asset.id && /\.jpg$/i.test(asset.url)) {
        setReview({ stage: 'saved', image })
      } else {
        setReview({ stage: 'error', message: saveFailure(response.status) })
      }
    } catch {
      if (accepts(controller)) setReview({ stage: 'error', message: unconfirmed })
    } finally {
      if (request.current === controller) {
        request.current = null
        uploading.current = false
      }
    }
  }

  return { available, review: available ? review : null, cancel, prepare, changeFormat, decoded, save }
}
