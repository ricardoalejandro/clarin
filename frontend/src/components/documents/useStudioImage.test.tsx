import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ChatInboxSession } from '@/components/chat/chatInboxSession'
import { buildDocumentDesign, chooseDesign } from '@/lib/documents/designs'
import { prepareStudioImage } from '@/lib/documents/studioImage'
import { useStudioImage } from './useStudioImage'

const ctx = vi.hoisted(() => ({ api: vi.fn(), scope: 'auth', session: 'session' }))
vi.mock('@/lib/authScope', () => ({ getAuthScope: () => ctx.scope, isAuthIdentityChanging: () => false }))
vi.mock('@/lib/api', () => ({
  api: ctx.api, getOnlineSessionTiming: () => ({ session: { account_id: 'studio', scope: ctx.session } }),
}))
vi.mock('@/lib/documents/studioImage', async original => ({
  ...await original<typeof import('@/lib/documents/studioImage')>(), prepareStudioImage: vi.fn(),
}))

const template = {
  id: 'sample', account_id: 'studio', revision: 1, name: 'Muestra', description: '', thumbnail_url: '', created_at: '', updated_at: '',
  ...buildDocumentDesign(chooseDesign('record')),
}
const identity = { id: 'maker', account_id: 'studio', scope: 'auth', sessionScope: 'session' }
const user = { ...identity, permissions: ['meta', 'meta.publish'] }
const session = { scope: 'session', account_id: 'studio' }
const overview = { account_id: 'studio', user_id: 'maker', can_publish: true, ready: true, media_ready: true }
const file = { blob: new Blob(['jpeg'], { type: 'image/jpeg' }), name: 'neutral.jpg', width: 100, height: 150 }
const id = '10000000-0000-4000-8000-000000000019'
const asset = { kind: 'image', id, url: 'asset:' + id + '.jpg', size: file.blob.size }
const revoke = vi.fn()
const prepare = vi.mocked(prepareStudioImage)
const uploads = () => ctx.api.mock.calls.filter(([path]) => path === '/api/meta/assets')

function mount() {
  return renderHook(() => useStudioImage(template), {
    wrapper: ({ children }) => <ChatInboxSession.Provider value={{ ...identity }}>{children}</ChatInboxSession.Provider>,
  })
}
async function review() {
  const hook = mount()
  await waitFor(() => expect(hook.result.current.available).toBe(true))
  await act(async () => { await hook.result.current.prepare() })
  const state = hook.result.current.review
  if (state?.stage !== 'checking') throw new Error('Falta la imagen para comprobar.')
  return { ...hook, decoded: (width = 100, height = 150) => act(() => hook.result.current.decoded(state.image, width, height)) }
}

beforeEach(() => {
  ctx.scope = 'auth'
  ctx.session = 'session'
  revoke.mockClear()
  vi.stubGlobal('URL', class extends URL { static createObjectURL = () => 'blob:review'; static revokeObjectURL = revoke })
  prepare.mockReset().mockResolvedValue(file)
  ctx.api.mockReset().mockImplementation(async path => {
    if (path === '/api/me') return { success: true, data: { user, session } }
    if (path === '/api/meta') return { success: true, data: overview }
    return { success: true, data: { success: true, asset } }
  })
})
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('conserva la revisión entre renders y exige decodificar la imagen antes de subirla una sola vez', async () => {
  const { result, decoded, rerender, unmount } = await review()
  await act(async () => { await result.current.save() })
  expect(uploads()).toHaveLength(0)
  decoded()
  rerender()
  expect(result.current.review?.stage).toBe('ready')
  await act(async () => { await Promise.all([result.current.save(), result.current.save()]) })
  expect(result.current.review?.stage).toBe('saved')
  expect(uploads()).toHaveLength(1)
  expect(uploads()[0][1]).toMatchObject({
    method: 'POST', authMode: 'passive', headers: { 'X-Requested-With': 'Clarin-Meta-studio-maker' },
  })
  unmount()
  expect(revoke).toHaveBeenCalledWith('blob:review')
})

it('descarta la imagen si el navegador detecta una resolución inesperada', async () => {
  const { result, decoded } = await review()
  decoded(0, 0)
  expect(result.current.review?.stage).toBe('error')
  expect(revoke).toHaveBeenCalledOnce()
  expect(uploads()).toHaveLength(0)
})

it('cancela formatos anteriores y acepta solo los bytes del último JPEG decodificado', async () => {
  const { result, decoded } = await review()
  decoded()
  const saveOriginal = result.current.save
  let finish!: (data: typeof file) => void
  prepare.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  let first!: Promise<void>
  act(() => { first = result.current.changeFormat('square') })
  const obsolete = prepare.mock.calls.at(-1)![1]
  expect(result.current.review).toEqual({ stage: 'formatting', format: 'square' })
  expect(revoke).toHaveBeenCalledOnce()
  const portrait = { ...file, width: 1080, height: 1350, blob: new Blob(['4x5!'], { type: 'image/jpeg' }) }
  prepare.mockResolvedValueOnce(portrait)
  await act(async () => { await result.current.changeFormat('portrait') })
  expect(obsolete.aborted).toBe(true)
  await act(async () => { finish({ ...file, width: 1080, height: 1080 }); await first })
  const latest = result.current.review
  if (latest?.stage !== 'checking') throw new Error('Falta la nueva comprobación.')
  expect(latest.image.blob).toBe(portrait.blob)
  decoded() // A detached image can still dispatch its previous load event.
  await act(async () => { await saveOriginal(); await result.current.save() })
  expect(result.current.review?.stage).toBe('checking')
  expect(uploads()).toHaveLength(0)
  act(() => result.current.decoded(latest.image, 1080, 1350))
  expect(result.current.review?.stage).toBe('ready')
  await act(async () => { await saveOriginal() })
  expect(uploads()).toHaveLength(0)
  const attach = vi.spyOn(FormData.prototype, 'set')
  try {
    await act(async () => { await result.current.save() })
    expect(attach).toHaveBeenCalledOnce()
    expect(attach.mock.calls[0][1]).toBe(portrait.blob)
    expect(result.current.review?.stage).toBe('saved')
    expect(uploads()).toHaveLength(1)
    expect(ctx.api.mock.calls.filter(([path]) => path === '/api/meta')).toHaveLength(1)
  } finally { attach.mockRestore() }
})

it('permite recuperar la copia original exacta sin repetir el render ni subir nada', async () => {
  const { result, decoded } = await review()
  decoded()
  prepare.mockResolvedValueOnce({ ...file, width: 1080, height: 1920 })
  await act(async () => { await result.current.changeFormat('story') })
  const story = result.current.review
  if (story?.stage !== 'checking') throw new Error('Falta la historia.')
  act(() => result.current.decoded(story.image, 1080, 1920))
  await act(async () => { await result.current.changeFormat('original') })
  const original = result.current.review
  if (original?.stage !== 'checking') throw new Error('Falta el original.')
  expect(original.image.blob).toBe(file.blob)
  expect(original.image.format).toBe('original')
  expect(prepare).toHaveBeenCalledTimes(2)
  expect(revoke).toHaveBeenCalledTimes(2)
  expect(uploads()).toHaveLength(0)
})

it('rechaza un solo píxel de diferencia en formatos fijos y no vuelve a usar la revisión anterior', async () => {
  const { result, decoded } = await review()
  decoded()
  prepare.mockResolvedValueOnce({ ...file, width: 1080, height: 1080 })
  await act(async () => { await result.current.changeFormat('square') })
  const next = result.current.review
  if (next?.stage !== 'checking') throw new Error('Falta el formato cuadrado.')
  act(() => result.current.decoded(next.image, 1080, 1079))
  expect(result.current.review?.stage).toBe('error')
  await act(async () => { await result.current.save() })
  expect(uploads()).toHaveLength(0)
  expect(revoke).toHaveBeenCalledTimes(2)
})

it('no conserva una adaptación que termina tras cambiar la sesión', async () => {
  const { result, decoded } = await review()
  decoded()
  prepare.mockImplementationOnce(async () => {
    ctx.session = 'another'
    return { ...file, width: 1080, height: 1920 }
  })
  await act(async () => { await result.current.changeFormat('story') })
  expect(result.current.review).toBeNull()
  expect(result.current.available).toBe(false)
  expect(revoke).toHaveBeenCalledOnce()
  expect(uploads()).toHaveLength(0)
})

it('bloquea una biblioteca de otra cuenta antes de generar el JPEG', async () => {
  const { result } = mount()
  await waitFor(() => expect(result.current.available).toBe(true))
  ctx.api.mockResolvedValueOnce({ success: true, data: { ...overview, account_id: 'another' } })
  await act(async () => { await result.current.prepare() })
  expect(result.current.review?.stage).toBe('error')
  expect(prepare).not.toHaveBeenCalled()
  expect(uploads()).toHaveLength(0)
})

it('vuelve a comprobar la sesión y los permisos justo antes de subir el archivo', async () => {
  const { result, decoded } = await review()
  decoded()
  ctx.api.mockResolvedValueOnce({ success: true, data: { user, session: { ...session, scope: 'new' } } })
  await act(async () => { await result.current.save() })
  expect(result.current.review).toMatchObject({ stage: 'error', message: expect.stringContaining('No se envió') })
  expect(uploads()).toHaveLength(0)
})

it('impide confirmar con una cuenta distinta y cancela una comprobación al desmontar', async () => {
  const { result, decoded, unmount } = await review()
  decoded()
  ctx.scope = 'other'
  await act(async () => { await result.current.save() })
  expect(uploads()).toHaveLength(0)
  ctx.scope = 'auth'
  let finish!: (value: unknown) => void
  ctx.api.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  let attempt!: Promise<void>
  act(() => { attempt = result.current.save() })
  const signal = ctx.api.mock.calls.at(-1)![1].signal
  unmount()
  expect(signal.aborted).toBe(true)
  finish({ success: true, data: { user, session } })
  await attempt
  expect(uploads()).toHaveLength(0)
})

it('cierra la revisión si cambia la sesión durante la comprobación y libera el JPEG', async () => {
  const { result, decoded } = await review()
  decoded()
  ctx.api.mockImplementationOnce(async () => {
    ctx.session = 'another'
    return { success: true, data: { user, session } }
  })
  await act(async () => { await result.current.save() })
  expect(result.current.review).toBeNull()
  expect(result.current.available).toBe(false)
  expect(uploads()).toHaveLength(0)
  expect(revoke).toHaveBeenCalledWith('blob:review')
})

it('no confunde un acuse incorrecto con un guardado y no repite una carga incierta', async () => {
  const { result, decoded } = await review()
  decoded()
  ctx.api.mockResolvedValueOnce({ success: true, data: { user, session } })
    .mockResolvedValueOnce({ success: true, data: { success: true, asset: { ...asset, url: 'asset:other.jpg' } } })
  await act(async () => { await result.current.save() })
  expect(result.current.review).toMatchObject({ stage: 'error', message: expect.stringContaining('No se confirmó') })
  await act(async () => { await result.current.save() })
  expect(uploads()).toHaveLength(1)
})
