import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ContactReviewWindow from './ContactReviewWindow'
import { ReviewBadge, ReviewCountProvider, ReviewNotice } from './ReviewCount'

const mocks = vi.hoisted(() => ({
  api: vi.fn(),
  listeners: new Set<(event: unknown) => void>(),
  merged: vi.fn(),
  removed: vi.fn(),
}))
vi.mock('@/lib/api', () => ({
  api: mocks.api,
  subscribeWebSocket: (listener: (value: unknown) => void) => {
    mocks.listeners.add(listener)
    return () => mocks.listeners.delete(listener)
  },
}))
vi.mock('@/components/offline-v5/ClarinRuntimeProvider', () => ({ useClarinRuntime: () => ({ requireOnline: () => true }) }))
vi.mock('@/components/operational-window/OperationalWindowShell', () => ({ default: ({ children, title }: { children: ReactNode; title: string }) => <div><h1>{title}</h1>{children}</div> }))

const contacts = [{ id: 'a', name: 'Taller' }, { id: 'b', name: 'Taller demo' }, { id: 'c', name: 'Taller tres' }]
const ids = new Set(['a', 'b', 'c'])
const pending = {
  group_key: 'demo', kind: 'contacts', confidence: 'high', reason: 'Coincidencia de prueba',
  contacts: contacts.slice(0, 2).map(contact => ({ contact, counts: { leads: 1, chats: 0 } })),
}
function success(data: object) { return { success: true, data: { success: true, ...data } } }
const preview = {
  token: 'review', keep_id: 'a', merge_ids: ['b', 'c'], contacts,
  fields: [{ field: 'custom_name', label: 'Nombre visible', final_value: 'Nombre propuesto', conflict: false }],
  tags: [{ id: 'tag', name: 'Etiqueta de prueba' }],
}
const props = { storageScope: 'qa', onMerged: mocks.merged, onRemove: mocks.removed, onClose: vi.fn() }
const emit = (event: unknown) => act(() => { mocks.listeners.forEach(listener => listener(event)) })
const button = (name: string) => screen.getByRole('button', { name })

beforeEach(() => {
  localStorage.clear()
  vi.resetAllMocks()
  mocks.api.mockResolvedValue(success({ preview }))
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

describe('contact review window', () => {
  it('compares only individually marked suggestions and supports undoing a dismissal', async () => {
    mocks.api.mockResolvedValueOnce(success({ groups: [pending], total: 1, count: 1 }))
      .mockResolvedValueOnce(success({ preview: { ...preview, contacts: contacts.slice(0, 2), merge_ids: ['b'] } }))
    render(<ContactReviewWindow {...props} />)
    expect(await screen.findByRole('button', { name: 'Revisar' })).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Comparar Taller' }))
    expect(button('Revisar')).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Comparar Taller demo' }))
    fireEvent.click(button('Revisar'))
    await screen.findByDisplayValue('Nombre propuesto')
    expect(JSON.parse(mocks.api.mock.calls[1][1].body)).toEqual({ keep_id: 'a', merge_ids: ['b'], kind: 'contacts' })
    mocks.api.mockResolvedValueOnce(success({ groups: [pending], total: 1 }))
      .mockResolvedValueOnce(success({})).mockResolvedValueOnce(success({ groups: [], total: 0 }))
    fireEvent.click(button('Revisar después'))
    fireEvent.click(await screen.findByRole('button', { name: 'Son personas distintas' }))
    fireEvent.click(button('Descartar sugerencia'))
    expect(await screen.findByText(/Sugerencia descartada/)).toBeInTheDocument()
    expect(JSON.parse(mocks.api.mock.calls[3][1].body)).toEqual({ group_key: 'demo', action: 'dismiss' })
    mocks.api.mockResolvedValueOnce(success({ groups: [{ ...pending, dismissed: true }], total: 1 }))
      .mockResolvedValueOnce(success({})).mockResolvedValueOnce(success({ groups: [], total: 0 }))
    fireEvent.click(button('Descartadas'))
    fireEvent.click(await screen.findByRole('button', { name: 'Restaurar' }))
    fireEvent.click(button('Restaurar sugerencia'))
    expect(await screen.findByText(/Se restauró la sugerencia/)).toBeInTheDocument()
    expect(JSON.parse(mocks.api.mock.calls[6][1].body)).toEqual({ group_key: 'demo', action: 'restore' })
    expect(mocks.merged).not.toHaveBeenCalled()
  })

  it('discards the previous confirmation after removing a source even when the next preview fails', async () => {
    mocks.api.mockResolvedValueOnce(success({ preview })).mockResolvedValueOnce({ success: false, error: 'No disponible' })
    render(<ContactReviewWindow {...props} manualIds={ids} />)
    await screen.findByDisplayValue('Nombre propuesto')
    expect(button('Confirmar unificación')).toBeEnabled()
    fireEvent.click(button('Retirar Taller tres de la comparación'))
    expect(mocks.removed).toHaveBeenCalledWith('c')
    expect(await screen.findByRole('alert')).toHaveTextContent('No disponible')
    expect(screen.queryByRole('button', { name: 'Confirmar unificación' })).not.toBeInTheDocument()
    expect(JSON.parse(mocks.api.mock.calls[1][1].body).merge_ids).toEqual(['b'])
  })

  it('rejects delayed reads after an affected member changed, and rejects stale writes with 409', async () => {
    let resolve!: (result: unknown) => void
    mocks.api.mockReturnValueOnce(new Promise(r => { resolve = r })).mockResolvedValueOnce(success({ preview }))
      .mockResolvedValueOnce({ success: false, status: 409, error: 'Cambió la titularidad' })
    render(<ContactReviewWindow {...props} manualIds={ids} />)
    emit({ event: 'contact_update', data: { contact_id: 'a' } })
    expect(mocks.api.mock.calls[0][1].signal.aborted).toBe(true)
    await act(async () => resolve(success({ preview })))
    expect(screen.queryByDisplayValue('Nombre propuesto')).not.toBeInTheDocument()
    fireEvent.click(button('Reintentar'))
    await screen.findByDisplayValue('Nombre propuesto')
    fireEvent.click(button('Confirmar unificación'))
    expect(await screen.findByText('Cambió la titularidad')).toBeInTheDocument()
    expect(button('Actualizar revisión')).toBeEnabled()
    expect(mocks.merged).not.toHaveBeenCalled()
  })

  it('requires Google and event choices and reuses the exact token and payload after a lost response', async () => {
    mocks.api.mockResolvedValueOnce(success({ preview: {
      ...preview, google_ids: ['b', 'c'], phones: ['111', '222'],
      fields: [...preview.fields, { field: 'phone', final_value: '111', label: 'Teléfono', conflict: true }],
      events: [{ event_id: 'event', name: 'Evento demo', stages: [{ id: 'one', name: 'Confirmado' }, { id: '__unassigned__', name: 'Sin etapa' }] }],
    } })).mockResolvedValueOnce({ success: false, error: 'Conexión' })
      .mockResolvedValueOnce(success({ contact: contacts[0], replayed: true }))
    render(<ContactReviewWindow {...props} manualIds={ids} />)
    fireEvent.change(await screen.findByDisplayValue('Nombre propuesto'), { target: { value: 'Editado' } })
    fireEvent.click(button('Etiqueta de prueba'))
    fireEvent.click(screen.getByRole('radio', { name: '222' }))
    expect(button('Confirmar unificación')).toBeDisabled()
    fireEvent.click(screen.getByRole('radio', { name: /Ficha 2.*Taller demo/ }))
    expect(button('Confirmar unificación')).toBeDisabled()
    fireEvent.click(screen.getByRole('radio', { name: 'Sin etapa' }))
    fireEvent.click(button('Confirmar unificación'))
    const retry = await screen.findByRole('button', { name: 'Reintentar confirmación' })
    expect(screen.getByDisplayValue('Editado')).toBeDisabled()
    expect(JSON.parse(mocks.api.mock.calls[1][1].body)).toEqual({
      kind: 'contacts', keep_id: 'a', merge_ids: ['b', 'c'], token: 'review', google_id: 'b', tag_ids: [],
      event_stages: { event: '__unassigned__' }, edits: { custom_name: 'Editado', phone: '222' },
    })
    fireEvent.click(retry)
    expect(await screen.findByText('La operación ya estaba guardada.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Ver ficha resultante' })).toHaveAttribute('href', '/dashboard/contacts?contact_id=a')
    expect(mocks.api.mock.calls[1][1].body).toBe(mocks.api.mock.calls[2][1].body)
    expect(mocks.merged).toHaveBeenCalledTimes(1)
  })

  it('keeps the count and dismissible notice consistent without polling for new messages', async () => {
    mocks.api.mockResolvedValueOnce(success({ count: 2 })).mockResolvedValueOnce(success({ count: 1 }))
    render(<ReviewCountProvider enabled><ReviewBadge /><ReviewNotice onReview={vi.fn()} /></ReviewCountProvider>)
    expect(await screen.findByText('2 sugerencias pendientes')).toBeVisible()
    fireEvent.click(button('Ocultar aviso de revisión'))
    expect(screen.queryByText('2 sugerencias pendientes')).not.toBeInTheDocument()
    expect(screen.getByLabelText('2 revisiones de contactos pendientes')).toBeVisible()
    emit({ event: 'new_message' })
    expect(mocks.api).toHaveBeenCalledTimes(1)
    emit({ event: 'contact_update', data: { action: 'review_changed' } })
    await waitFor(() => expect(screen.getByText('1 sugerencia pendiente')).toBeVisible())
  })
})
