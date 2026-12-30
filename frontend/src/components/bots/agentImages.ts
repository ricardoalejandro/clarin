'use client'

import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { botOptions } from './useBotWorkspace'

export type ImageScope = { account: string; user: string }
export type AgentImage = { id: string; name: string; size: number; thumbnail: string }
type LibraryReply = {
  account_id: string
  images?: AgentImage[]
  image?: AgentImage
  id?: string
  existing?: boolean
  text?: string
}
export const libraryPath = '/api/ai-bots/images'
export const maxImages = 8
const maxBytes = 5 * 1024 * 1024
const validImage = (value?: AgentImage): value is AgentImage =>
  !!value &&
  /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(value.id) &&
  !!value.name &&
  typeof value.name === 'string' &&
  Number.isInteger(value.size) &&
  value.size > 0 &&
  value.size <= maxBytes &&
  typeof value.thumbnail === 'string' &&
  value.thumbnail.length < 34000 &&
  /^[a-zA-Z0-9+/]+=*$/.test(value.thumbnail)
export const imageTitle = (name: string) =>
  name
    .replace(/\.(?:png|jpe?g)$/i, '')
    .replace(/[_-]+/g, ' ')
    .trim()
    .slice(0, 100)
export const imageSize = (bytes: number) =>
  bytes >= 1048576 ? (bytes / 1048576).toFixed(1) + ' MB' : Math.max(1, Math.round(bytes / 1024)) + ' KB'
export function uploadProblem(file: File) {
  if (!/\.(?:jpe?g|png)$/i.test(file.name) || !['image/jpeg', 'image/png', ''].includes(file.type) || !file.size)
    return 'Selecciona una imagen JPG o PNG.'
  if (file.size > maxBytes) return 'La imagen supera el máximo de 5 MB.'
  return ''
}

type LibraryAction = 'list' | 'upload' | 'remove' | 'read'
export function useAgentImages({ account, user }: ImageScope, enabled: boolean) {
  const [images, setImages] = useState<AgentImage[]>([])
  const [action, setAction] = useState<LibraryAction>()
  const [error, setError] = useState('')
  const [loaded, setLoaded] = useState(false)
  const active = useRef<AbortController | null>(null)
  const scope = account + '/' + user
  const [owner, setOwner] = useState(scope)
  const valid = owner === scope

  async function request(kind: LibraryAction, path = '', payload?: FormData | Record<string, unknown>) {
    if (active.current || !valid) return
    const controller = new AbortController()
    active.current = controller
    const timer = window.setTimeout(() => controller.abort(), kind === 'list' ? 12000 : 48000)
    setError('')
    setAction(kind)
    try {
      const result = await api<LibraryReply>(libraryPath + path, {
        ...botOptions(account, user),
        method: kind === 'list' ? 'GET' : kind === 'remove' ? 'DELETE' : 'POST',
        body: payload instanceof FormData ? payload : payload ? JSON.stringify(payload) : undefined,
        signal: controller.signal,
      })
      if (active.current !== controller) return
      const data = result.data
      if (!result.success || data?.account_id !== account) {
        setError(
          result.status === 401
            ? 'Verifica tu sesión para continuar.'
            : result.error || 'No se pudo abrir la biblioteca. Vuelve a intentarlo.'
        )
        return
      }
      if (kind === 'list' && Array.isArray(data.images) && data.images.every(validImage)) {
        setImages(data.images)
        setLoaded(true)
      } else if (kind === 'upload' && validImage(data.image)) {
        const image = data.image
        setImages((current) => [image, ...current.filter((item) => item.id !== image.id)])
      } else if (kind === 'remove' && data.id && path === '/' + data.id) {
        setImages((current) => current.filter((item) => item.id !== data.id))
      } else if (
        !(
          kind === 'read' &&
          data.id &&
          path === '/' + data.id + '/describe' &&
          typeof data.text === 'string' &&
          data.text.trim()
        )
      ) {
        setError('La respuesta está incompleta. Actualiza la biblioteca.')
        return
      }
      return data
    } catch {
      if (active.current === controller) setError('No se pudo completar la operación. Actualiza la biblioteca.')
    } finally {
      window.clearTimeout(timer)
      if (active.current === controller) {
        active.current = null
        setAction(undefined)
      }
    }
  }
  function cancel() {
    active.current?.abort()
    active.current = null
  }
  useEffect(() => {
    setOwner(scope)
    setLoaded(false)
    setAction(undefined)
    setImages([])
    setError('')
    return cancel
  }, [scope])
  useEffect(() => {
    if (valid && enabled && !loaded && !active.current) void request('list')
    // Loading depends on entry into a screen with linked images, never on typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [enabled, valid, loaded, scope])
  return {
    images: valid ? images : [],
    action,
    loaded: valid && loaded,
    error: valid ? error : '',
    clearError: () => setError(''),
    report: setError,
    refresh: () => request('list'),
    upload: async (file: File) => {
      const message = uploadProblem(file)
      if (message) {
        setError(message)
        return
      }
      const data = new FormData()
      data.append('file', file)
      return request('upload', '', data)
    },
    remove: (id: string) => request('remove', '/' + id, { confirmed: true }),
    read: (id: string, model: string, keyRevision: number) =>
      request('read', '/' + id + '/describe', { confirmed: true, model, key_revision: keyRevision }),
  }
}
export type AgentImageLibrary = ReturnType<typeof useAgentImages>
