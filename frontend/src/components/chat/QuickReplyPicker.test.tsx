import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { QuickReply } from '@/types/quick-reply'
import QuickReplyPicker from './QuickReplyPicker'

afterEach(cleanup)

const reply: QuickReply = {
  id: 'r', shortcut: 'charla', title: 'Charla', body: 'Otro texto', updated_at: '',
  attachments: [{ id: 'i', media_type: 'image', media_url: '/example.png', media_filename: 'img.png', caption: 'Entrada gratuita', position: 0 }],
  items: [{ id: '1', type: 'media', attachment_id: 'i' }, { id: '2', type: 'text', text: 'A las seis' }],
}
function props() {
  return {
    replies: [reply], isOpen: true, filter: '', loading: false, error: '', hasMore: false, loadingMore: false,
    anchorRef: { current: document.createElement('div') }, onSelect: vi.fn(), onClose: vi.fn(), onLoadMore: vi.fn(), onRetry: vi.fn(),
  }
}

describe('Atajos en el pie de un adjunto', () => {
  it('permite insertar el texto mostrado sin cambiar la respuesta del catálogo', () => {
    const p = props()
    render(<QuickReplyPicker {...p} captionOnly />)
    expect(screen.getByRole('option')).toHaveTextContent('Entrada gratuita A las seis')
    expect(screen.queryByText(/1 adjunto/)).toBeNull()
    fireEvent.keyDown(document, { key: 'Enter', isComposing: true })
    fireEvent.keyDown(document, { key: 'Enter', repeat: true })
    expect(p.onSelect).not.toHaveBeenCalled()
    expect(fireEvent.keyDown(document, { key: 'Enter' })).toBe(false)
    expect(p.onSelect).toHaveBeenCalledWith(expect.objectContaining({ body: 'Entrada gratuita\n\nA las seis' }))
    expect(reply.body).toBe('Otro texto')
  })
  it('conserva la secuencia completa en el compositor normal', () => {
    const p = props()
    render(<QuickReplyPicker {...p} />)
    fireEvent.click(screen.getByRole('option'))
    expect(p.onSelect.mock.calls[0][0]).toBe(reply)
  })
  it.each([{ loading: true }, { error: 'Error de red' }, { replies: [] }])('bloquea Enter sin seleccionar un resultado obsoleto con %o', state => {
    const p = props()
    render(<QuickReplyPicker {...p} {...state} captionOnly />)
    expect(screen.queryByRole('option')).toBeNull()
    expect(fireEvent.keyDown(document, { key: 'Enter' })).toBe(false)
    expect(p.onSelect).not.toHaveBeenCalled()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(p.onClose).toHaveBeenCalledOnce()
  })
  it('permite cargar otra página si la primera solo tiene archivos sin texto', () => {
    const p = props()
    const onlyMedia = { ...reply, body: '', items: [reply.items![0]], attachments: [{ ...reply.attachments[0], caption: '' }] }
    render(<QuickReplyPicker {...p} replies={[onlyMedia]} captionOnly hasMore />)
    expect(screen.queryByRole('option')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Mostrar más' }))
    expect(p.onLoadMore).toHaveBeenCalledOnce()
  })
})
