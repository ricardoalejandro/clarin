import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ChatInboxSession } from '@/components/chat/chatInboxSession'
import { buildDocumentDesign, chooseDesign } from '@/lib/documents/designs'
import { studioImageGeometry } from '@/lib/documents/studioImage'
import { renderDocumentSnapshot } from '@/lib/fabric/export'
import DesignPreviewDialog from './DesignPreviewDialog'

const context = vi.hoisted(() => ({ scope: 'test-a', api: vi.fn() }))
vi.mock('@/lib/authScope', () => ({ getAuthScope: () => context.scope, isAuthIdentityChanging: () => false }))
vi.mock('@/lib/api', () => ({
  api: context.api, getOnlineSessionTiming: () => ({ session: { scope: 'session', account_id: 'test' } }),
}))
vi.mock('@/lib/fabric/export', async original => ({
  ...await original<typeof import('@/lib/fabric/export')>(), renderDocumentSnapshot: vi.fn(),
}))
vi.mock('@/components/storage/StorageDialog', () => ({
  StorageDialog: ({ title, children, footer }: any) => <section role="dialog" aria-label={title}>{children}{footer}</section>,
}))
const template = {
  id: 'test', account_id: 'test', revision: 1, name: 'Taller', description: '', thumbnail_url: '', created_at: '', updated_at: '',
  ...buildDocumentDesign(chooseDesign('record')),
}
let complete: (value: Blob) => void
const renderPreview = vi.mocked(renderDocumentSnapshot)
const create = vi.fn(() => 'blob:proof')
const revoke = vi.fn()
beforeEach(() => {
  context.scope = 'test-a'
  context.api.mockReset()
  create.mockClear()
  revoke.mockClear()
  vi.stubGlobal('URL', class extends URL { static createObjectURL = create; static revokeObjectURL = revoke })
  renderPreview.mockReset().mockImplementationOnce(() => new Promise(resolve => { complete = resolve })).mockResolvedValue(new Blob())
})
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.useRealTimers() })

it('keeps the preview of a static design focused on the image and download', async () => {
  const design = { ...template, name: 'Feria del libro', ...buildDocumentDesign(chooseDesign('bookfair')) }
  const onClose = vi.fn()
  const { unmount } = render(<DesignPreviewDialog template={design} onClose={onClose} />)
  await act(async () => complete(new Blob()))
  expect(await screen.findByRole('img', { name: 'Vista previa · Feria del libro' })).toHaveAttribute('src', 'blob:proof')
  expect(screen.queryByRole('button', { name: /Datos de ejemplo|Nombre largo|Marcadores/ })).toBeNull()
  expect(screen.getByText(/pulsa Exportar/)).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'Ampliar vista previa' }))
  expect(screen.getByRole('button', { name: 'Ajustar vista previa' })).toBeEnabled()
  fireEvent.click(screen.getByRole('button', { name: 'Volver al editor' }))
  expect(onClose).toHaveBeenCalledOnce()
  unmount()
  expect(revoke).toHaveBeenCalledWith('blob:proof')
})

it('ignores late results, keeps the marker version available and revokes each preview URL', async () => {
  const before = JSON.stringify(template)
  const { unmount } = render(<DesignPreviewDialog template={template} onClose={vi.fn()} />)
  expect(screen.getByRole('status')).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'Nombre largo' }))
  expect(renderPreview.mock.calls[0][1].signal?.aborted).toBe(true)
  expect(await screen.findByRole('img', { name: 'Vista previa · Nombre largo' })).toHaveAttribute('src', 'blob:proof')
  await act(async () => complete(new Blob()))
  expect(create).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', { name: 'Ampliar vista previa' }))
  expect(screen.getByRole('button', { name: 'Ajustar vista previa' })).toBeEnabled()
  fireEvent.click(screen.getByRole('button', { name: 'Marcadores' }))
  await screen.findByRole('img', { name: 'Vista previa · Marcadores' })
  expect(renderPreview.mock.calls[2][0].canvasJson).toEqual(template.canvas_json)
  expect(revoke).toHaveBeenCalledTimes(1)
  unmount()
  expect(revoke).toHaveBeenCalledTimes(2)
  expect(JSON.stringify(template)).toBe(before)
})

it('allows retry after a blocked render and marks unmatched custom fields', async () => {
  vi.useFakeTimers()
  render(<DesignPreviewDialog template={{ ...template, fields_used: ['campo_personal'] }} onClose={vi.fn()} />)
  await act(async () => vi.advanceTimersByTimeAsync(30_000))
  expect(screen.getByRole('alert')).toHaveTextContent('30 segundos')
  expect(renderPreview.mock.calls[0][1].signal?.aborted).toBe(true)
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Reintentar' })) })
  expect(screen.getByRole('img')).toBeVisible()
  expect(screen.getByText(/campo_personal/)).toBeVisible()
  await act(async () => complete(new Blob()))
  expect(create).toHaveBeenCalledTimes(1)
})

it('drops a raster received after the account changes', async () => {
  render(<DesignPreviewDialog template={template} onClose={vi.fn()} />)
  context.scope = 'test-b'
  await act(async () => complete(new Blob()))
  expect(create).not.toHaveBeenCalled()
  expect(screen.queryByRole('img')).toBeNull()
})

it('solo habilita la confirmación cuando se muestra el JPEG del formato elegido', async () => {
  const before = JSON.stringify(template)
  const user = { id: 'maker', account_id: 'test', permissions: ['meta', 'meta.publish'] }
  const session = { scope: 'session', account_id: 'test' }
  context.api.mockResolvedValueOnce({ success: true, data: { user, session } }).mockResolvedValueOnce({
    success: true, data: { account_id: 'test', user_id: 'maker', can_publish: true, media_ready: true, ready: true },
  })
  const jpeg = new Blob(['review'], { type: 'image/jpeg' })
  renderPreview.mockReset().mockResolvedValue(jpeg)
  render(<ChatInboxSession.Provider value={{ ...user, sessionScope: session.scope, scope: context.scope }}>
    <DesignPreviewDialog template={template} onClose={vi.fn()} />
  </ChatInboxSession.Provider>)
  await screen.findByRole('img', { name: /Vista previa/ })
  fireEvent.click(await screen.findByRole('button', { name: 'Guardar en Estudio Meta' }))
  const format = within(await screen.findByRole('group', { name: 'Formato de salida' }))
  const save = screen.getByRole('button', { name: 'Guardar copia privada' })
  const decode = (width: number, height: number) => {
    const image = screen.getByRole('img', { name: 'Copia JPEG para Estudio Meta' })
    Object.defineProperties(image, { naturalWidth: { value: width }, naturalHeight: { value: height } })
    fireEvent.load(image)
  }
  expect(format.getAllByRole('radio')).toHaveLength(4)
  expect(format.getByRole('radio', { name: 'Original' })).toBeChecked()
  expect(save).toBeDisabled()
  const snapshot = renderPreview.mock.calls.at(-1)![0]
  const original = studioImageGeometry(snapshot.width, snapshot.height)
  decode(original.width, original.height)
  expect(save).toBeEnabled()
  fireEvent.click(screen.getByRole('button', { name: 'Examinar JPEG al 100 %' }))
  renderPreview.mockImplementationOnce(() => new Promise(resolve => { complete = resolve }))
  const story = format.getByRole('radio', { name: /Historia de Instagram · 1080 × 1920 px/ })
  story.focus()
  fireEvent.click(story)
  expect(story).toBeChecked()
  expect(story).toHaveFocus()
  expect(screen.getByRole('status')).toHaveTextContent('Ajustando el formato')
  expect(screen.queryByRole('img')).toBeNull()
  expect(save).toBeDisabled()
  await act(async () => complete(jpeg))
  expect(save).toBeDisabled()
  decode(1080, 1920)
  expect(save).toBeEnabled()
  expect(story).toHaveFocus()
  expect(screen.getByRole('button', { name: 'Examinar JPEG al 100 %' })).toBeEnabled()
  expect(screen.getByText(/JPEG · 1080 × 1920 px/)).toBeVisible()
  expect(context.api.mock.calls.map(call => call[0])).toEqual(['/api/me', '/api/meta'])
  expect(JSON.stringify(template)).toBe(before)
})
