import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import BotLibrary, { importedBotText } from './BotLibrary'

const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('@/lib/api', () => ({ api: request }))

const shared = {
  account_id: 'account', id: 'shared', bot_count: 2, title: 'Depósitos',
  content: 'Se aceptan transferencias.', updated_at: '2026-05-01T20:00:00Z',
}
const alone = { ...shared, id: 'alone', bot_count: 0, title: 'Horarios', content: 'De martes a sábado.' }
const success = (data: object) => ({ success: true, status: 200, data: { success: true, ...data } })
const list = success({ articles: [shared, alone] })
const changes = vi.fn()
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const change = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })
const renderLibrary = (value: string[] = []) => render(<BotLibrary accountId="account" value={value} change={changes} />)

beforeEach(() => {
  request.mockReset()
  changes.mockReset()
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
})
afterEach(() => { cleanup(); vi.useRealTimers() })

it('filters titles and content after 500 ms, then changes only the draft selection', async () => {
  request.mockResolvedValueOnce(list)
  renderLibrary([shared.id])
  await screen.findByLabelText('Vincular Horarios')
  expect(screen.getByLabelText('Vincular Depósitos')).toBeChecked()
  vi.useFakeTimers()
  change('Buscar artículos', 'sabado')
  act(() => vi.advanceTimersByTime(499))
  expect(screen.getByLabelText('Vincular Depósitos')).toBeDisabled()
  act(() => vi.advanceTimersByTime(1))
  expect(screen.queryByLabelText('Vincular Depósitos')).not.toBeInTheDocument()
  fireEvent.click(screen.getByLabelText('Vincular Horarios'))
  expect(changes).toHaveBeenCalledWith(['shared', 'alone'])
  click('Selección (1)')
  expect(screen.queryByLabelText('Vincular Horarios')).not.toBeInTheDocument()
  fireEvent.click(screen.getByLabelText('Vincular Depósitos'))
  expect(changes).toHaveBeenLastCalledWith([])
  expect(request).toHaveBeenCalledOnce()
})

it('imports a local .txt file only into a draft and links the created article on request', async () => {
  request.mockResolvedValueOnce(success({ articles: [shared] })).mockResolvedValueOnce(success({ article: alone }))
  renderLibrary([shared.id])
  await screen.findByLabelText('Buscar artículos')
  click('Nuevo artículo')
  const file = new File([alone.content], 'Horarios.txt', { type: 'text/plain' })
  fireEvent.change(screen.getByLabelText('Archivo de texto'), { target: { files: [file] } })
  await waitFor(() => expect(screen.getByLabelText('Contenido')).toHaveValue(alone.content))
  expect(screen.getByLabelText('Título')).toHaveValue('Horarios')
  expect(request).toHaveBeenCalledOnce()
  click('Crear artículo')
  await screen.findByText(/Guarda el bot para vincularlo/)
  expect(request.mock.calls[1][0]).toBe('/api/bots/ai/library')
  expect(request.mock.calls[1][1].method).toBe('POST')
  expect(JSON.parse(request.mock.calls[1][1].body)).toEqual({ account_id: 'account', title: alone.title, content: alone.content })
  expect(changes).toHaveBeenCalledWith(['shared', 'alone'])
})

it('refuses malformed, binary and oversized text without truncating Unicode characters', () => {
  const parse = (s: string) => importedBotText(new TextEncoder().encode(s).buffer as ArrayBuffer)
  expect(parse('\uFEFFHola\r\nPerú')).toBe('Hola\nPerú')
  expect(parse('🌻'.repeat(12000))).toHaveLength(24000)
  expect(() => parse('🌻'.repeat(12001))).toThrow(/12 000/)
  expect(() => parse('texto\u0000')).toThrow(/legible/)
  expect(() => importedBotText(new Uint8Array([255]).buffer)).toThrow(/UTF-8/)
})

it('confirms shared impacts, guards by version and number of bots, and requires reload on conflict', async () => {
  request.mockResolvedValueOnce(list).mockResolvedValueOnce({ status: 409, success: false }).mockResolvedValueOnce(list)
  renderLibrary([shared.id])
  await screen.findByLabelText('Vincular Depósitos')
  click('Editar Depósitos')
  change('Contenido', ' ' + shared.content + '\n')
  expect(screen.getByRole('button', { name: 'Guardar artículo' })).toBeDisabled()
  change('Contenido', 'Texto corregido')
  click('Guardar artículo')
  expect(screen.getByText(/seguimientos y confirmaciones/)).toBeVisible()
  expect(request).toHaveBeenCalledOnce()
  click('Actualizar para todos')
  expect(await screen.findByRole('alert')).toHaveTextContent('La biblioteca cambió')
  const [url, options] = request.mock.calls[1]
  expect(url).toBe('/api/bots/ai/library/shared')
  expect(options.method).toBe('PUT')
  expect(JSON.parse(options.body)).toEqual({
    account_id: 'account', updated_at: shared.updated_at, bot_count: 2, title: shared.title, content: 'Texto corregido',
  })
  expect(screen.getByLabelText('Contenido')).toHaveValue('Texto corregido')
  click('Recargar biblioteca')
  await waitFor(() => expect(screen.getByLabelText('Vincular Depósitos')).toBeEnabled())
  expect(changes).not.toHaveBeenCalled()
})

it('sends a scoped and versioned DELETE only after confirmation and removes just the deleted ID', async () => {
  request.mockResolvedValueOnce(list).mockResolvedValueOnce(success({}))
  renderLibrary([shared.id, alone.id])
  await screen.findByLabelText('Vincular Depósitos')
  click('Eliminar Depósitos')
  expect(request).toHaveBeenCalledOnce()
  expect(screen.getByText(/se quitará de 2 bots/)).toBeVisible()
  click('Eliminar artículo')
  await screen.findByText('Artículo eliminado de la cuenta.')
  const [url, options] = request.mock.calls[1]
  expect(url).toBe('/api/bots/ai/library/shared')
  expect(options.method).toBe('DELETE')
  expect(JSON.parse(options.body)).toEqual({ account_id: 'account', updated_at: shared.updated_at, bot_count: 2 })
  expect(changes).toHaveBeenCalledWith(['alone'])
  expect(screen.queryByLabelText('Vincular Depósitos')).not.toBeInTheDocument()
})

it('rejects content from another account and allows removal of stale draft links', async () => {
  request.mockResolvedValueOnce(success({ articles: [{ ...shared, account_id: 'elsewhere' }] })).mockResolvedValueOnce(list)
  renderLibrary(['absent', alone.id])
  expect(await screen.findByRole('alert')).toHaveTextContent('No se pudo cargar')
  expect(screen.queryByText('Depósitos')).not.toBeInTheDocument()
  click('Reintentar')
  await screen.findByText(/ya no existen/)
  click('Quitar de la selección (1)')
  expect(changes).toHaveBeenCalledWith(['alone'])
})

it('updates an unlinked article without altering the draft or asking to update other bots', async () => {
  const saved = { ...alone, title: 'Horarios de atención', updated_at: '2026-05-02T20:00:00Z' }
  request.mockResolvedValueOnce(list).mockResolvedValueOnce(success({ article: saved }))
  renderLibrary([shared.id])
  await screen.findByLabelText('Vincular Horarios')
  click('Editar Horarios')
  change('Título', saved.title)
  click('Guardar artículo')
  await screen.findByLabelText('Vincular Horarios de atención')
  expect(changes).not.toHaveBeenCalled()
  expect(JSON.parse(request.mock.calls[1][1].body)).toEqual({
    account_id: 'account', updated_at: alone.updated_at, bot_count: 0, title: saved.title, content: alone.content,
  })
  expect(screen.getByLabelText('Vincular Depósitos')).toBeChecked()
})

it('aborts the article request if the editor switches accounts', async () => {
  request.mockReturnValueOnce(new Promise(() => {})).mockResolvedValueOnce(list)
  const { rerender } = render(<BotLibrary accountId="previous" value={[]} change={changes} />)
  rerender(<BotLibrary accountId="account" value={[]} change={changes} />)
  await screen.findByLabelText('Vincular Horarios')
  expect(request.mock.calls[0][1].signal.aborted).toBe(true)
})
