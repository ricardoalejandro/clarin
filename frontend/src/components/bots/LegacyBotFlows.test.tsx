import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import LegacyBotFlows from './LegacyBotFlows'

const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('@/lib/api', () => ({ api: request }))
const ok = (data: object) => ({ success: true, data: { success: true, ...data } })
const flow = {
  id: 'flow-a', account_id: 'account-a', name: 'Bienvenida', description: 'Para pruebas', channel: 'whatsapp',
  is_published: false, is_active: false, draft_version: 2, published_version: 0, trigger_type: 'message_received',
  trigger_config: { source: 'custom' }, graph: {
    nodes: [
      { id: 'start', type: 'trigger', data: { label: 'Inicio' } },
      { id: 'reply', type: 'send_whatsapp', data: { message_template: 'Mensaje anterior', extra: 'preserved' } },
    ],
    edges: [{ id: 'link', source: 'start', target: 'reply' }],
  },
}

beforeEach(() => {
  request.mockReset()
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
})
afterEach(() => { cleanup() })

const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
async function openFlow() {
  render(<LegacyBotFlows />)
  fireEvent.click(await screen.findByRole('button', { name: /Bienvenida/ }))
}

it('keeps the advanced editor collapsed, edits only the response, and preserves the draft after a failed save', async () => {
  request.mockResolvedValueOnce(ok({ bots: [flow] })).mockResolvedValueOnce({ success: false })
    .mockResolvedValueOnce(ok({ bot: { ...flow, draft_version: 3 } }))
  await openFlow()
  click('Editar')
  expect(screen.getByText('Editor avanzado').closest('details')).not.toHaveAttribute('open')
  fireEvent.change(screen.getByLabelText('Respuesta del bot'), { target: { value: 'Nueva respuesta' } })
  click('Guardar borrador')
  await screen.findByText(/Conservamos tu borrador/)
  expect(screen.getByLabelText('Respuesta del bot')).toHaveValue('Nueva respuesta')
  expect(request.mock.calls[1][0]).toBe('/api/bots/flow-a')
  const payload = JSON.parse(request.mock.calls[1][1].body)
  expect(payload.trigger_config).toEqual(flow.trigger_config)
  expect(payload.graph.edges).toEqual(flow.graph.edges)
  expect(payload.graph.nodes[1].data).toEqual({ message_template: 'Nueva respuesta', extra: 'preserved' })
  click('Guardar borrador')
  await screen.findByText('Versión 3')
  expect(request).toHaveBeenCalledTimes(3)
})

it('rejects dangling graph links, protects unsaved edits and creates a text flow without enabling delivery', async () => {
  const dirty = vi.fn()
  request.mockResolvedValueOnce(ok({ bots: [] })).mockResolvedValueOnce(ok({ bot: flow }))
  render(<LegacyBotFlows onDirtyChange={dirty} />)
  await screen.findByText('Sin flujos clásicos')
  click('Nuevo flujo')
  fireEvent.change(screen.getByLabelText('Nombre'), { target: { value: 'Bienvenida' } })
  fireEvent.change(screen.getByLabelText('Estructura JSON'), { target: { value: '{"nodes":[],"edges":[{"source":"abc","target":"123"}]}' } })
  expect(screen.getByRole('button', { name: 'Guardar borrador' })).toBeDisabled()
  expect(dirty).toHaveBeenLastCalledWith(true)
  click('Cancelar')
  click('Volver')
  expect(screen.getByLabelText('Nombre')).toHaveValue('Bienvenida')
  click('Cancelar')
  click('Descartar cambios')
  expect(dirty).toHaveBeenLastCalledWith(false)
  click('Nuevo flujo')
  fireEvent.change(screen.getByLabelText('Nombre'), { target: { value: 'Bienvenida' } })
  click('Guardar borrador')
  await screen.findByText('Borrador guardado.')
  expect(request.mock.calls[1][1].method).toBe('POST')
  expect(JSON.parse(request.mock.calls[1][1].body)).toMatchObject({ is_active: false, name: 'Bienvenida' })
})

it('shows human-readable simulation output, published version and destructive confirmation', async () => {
  request.mockResolvedValueOnce(ok({ bots: [flow] }))
    .mockResolvedValueOnce(ok({ result: { flow_id: flow.id, ended: true, steps: [
      { node_id: 'reply', node_type: 'send_message', output: { message: 'Prueba correcta', send_blocked: true } },
    ] } }))
    .mockResolvedValueOnce(ok({ bot: { ...flow, is_published: true, published_version: 2 } }))
    .mockResolvedValueOnce(ok({}))
  await openFlow()
  click('Probar')
  await screen.findByText('Prueba correcta')
  expect(request.mock.calls[1][0]).toBe('/api/bots/flow-a/simulate')
  click('Publicar versión')
  await screen.findByText('Versión 2 publicada para pruebas.')
  expect(screen.queryByRole('button', { name: 'Publicar versión' })).toBeNull()
  click('Eliminar flujo')
  click('Volver')
  expect(request).toHaveBeenCalledTimes(3)
  click('Eliminar flujo')
  click('Eliminar definitivamente')
  await waitFor(() => expect(screen.getByText('Sin flujos clásicos')).toBeInTheDocument())
  expect(request.mock.calls[3][1].method).toBe('DELETE')
})
