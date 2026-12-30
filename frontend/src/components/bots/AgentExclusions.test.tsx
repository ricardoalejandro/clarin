import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { AgentExclusions, AgentExclusionSection, exclusionDraft } from './AgentExclusions'

vi.mock('@/lib/api', () => ({ api: vi.fn() }))
const request = vi.mocked(api)
const a = '51900000001',
  b = '51900000002'
const props = {
  account: 'a',
  user: 'u',
  bot: 'bot',
  name: 'Luna',
  onAccessFailure: vi.fn(() => false),
  onClose: vi.fn(),
}
const response = (phones: string[] = [], token = 'a', id = 'bot') => ({
  success: true,
  status: 200,
  data: { account_id: 'a', bot_id: id, phones, limit: 500, version: token.repeat(64) },
})
const body = (idx: number) => JSON.parse(String(request.mock.calls[idx][1]?.body))
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const field = () => screen.getByLabelText('Números con código de país')

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.clearAllMocks()
  request.mockReset()
})

describe('Excepciones de WhatsApp', () => {
  it('acepta formatos internacionales sin adivinar países o combinar números', () => {
    expect(exclusionDraft('+51 900 000 001\n00 51 (900) 000-002', [], 500)).toEqual({ phones: [a, b], error: '' })
    expect(exclusionDraft(a + ', +' + a, [], 500).error).toMatch(/repetido/)
    expect(exclusionDraft(a, [a], 500).error).toMatch(/ya está/)
    expect(exclusionDraft(a, [b], 1).error).toMatch(/máximo/)
    for (const invalid of [
      '00000123',
      '++51900000001',
      '51900000001@lid',
      '+51900ext000001',
      '12+345678',
      '(1234567',
      '+001234567',
      '1234567890123456',
    ]) {
      expect(exclusionDraft(invalid, [], 500).error).not.toBe('')
    }
  })

  it('gestiona un agente guardado sin línea, avisa de solapamientos y muestra la cifra persistida', async () => {
    const { rerender } = render(<AgentExclusionSection {...props} bot="" pilot="" />)
    expect(screen.getByText(/Guarda el agente/)).toBeVisible()
    expect(request).not.toHaveBeenCalled()
    request
      .mockResolvedValueOnce(response([a]))
      .mockResolvedValueOnce(response([a]))
      .mockResolvedValueOnce(response([a, b], 'b'))
      .mockResolvedValueOnce(response([a, b], 'b'))
    rerender(<AgentExclusionSection {...props} pilot="+51 900 000 001" />)
    expect(await screen.findByText(/número de prueba está excluido/)).toBeVisible()
    click('Gestionar excepciones')
    await screen.findByText('Números excluidos · 1')
    fireEvent.change(field(), { target: { value: '+51 900 000 002' } })
    click('Excluir número')
    expect(await screen.findByText(/quedó excluido/)).toBeVisible()
    expect(body(2)).toEqual({ action: 'add', phones: [b], version: 'a'.repeat(64), confirmed: true })
    expect(request.mock.calls[2][1]).toMatchObject({
      method: 'POST',
      verifyAccess: true,
      headers: { 'X-Requested-With': 'Clarin-Bots-a-u' },
    })
    click('Cerrar')
    expect(await screen.findByText('2')).toBeVisible()
    expect(request.mock.calls.filter((_, i) => body(i).action === 'add')).toHaveLength(1)
  })

  it('el atajo de un número excluido requiere confirmación y respeta cancelar', async () => {
    request.mockResolvedValueOnce(response([a])).mockResolvedValueOnce(response([], 'b'))
    render(<AgentExclusions {...props} phone={a} />)
    await screen.findByText(/de las excepciones\?/)
    expect(request).toHaveBeenCalledTimes(1)
    click('Cancelar')
    click('Quitar +' + a)
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.getByRole('button', { name: 'Quitar +' + a })).toHaveFocus()
    click('Quitar +' + a)
    click('Quitar excepción')
    expect(await screen.findByText(/Se mantienen las pausas/)).toBeVisible()
    expect(body(1)).toEqual({ action: 'remove', phones: [a], version: 'a'.repeat(64), confirmed: true })
    expect(field()).toHaveValue('')
  })

  it('conserva la entrada tras un conflicto, actualiza la lista una vez y nunca reintenta el cambio', async () => {
    request
      .mockResolvedValueOnce(response())
      .mockResolvedValueOnce({ success: false, status: 409 })
      .mockResolvedValueOnce(response([b], 'c'))
    render(<AgentExclusions {...props} phone={a} />)
    await screen.findByText('Números excluidos · 0')
    expect(field()).toHaveValue('+' + a)
    click('Excluir número')
    expect(await screen.findByText(/Las excepciones cambiaron/)).toBeVisible()
    expect(screen.getByText('+' + b)).toBeVisible()
    expect(field()).toHaveValue('+' + a)
    expect(request.mock.calls.map((_, i) => body(i).action)).toEqual(['view', 'add', 'view'])
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.getByText(/Hay números sin guardar/)).toBeVisible()
    click('Seguir editando')
    expect(field()).toHaveValue('+' + a)
    expect(props.onClose).not.toHaveBeenCalled()
  })

  it('rechaza una respuesta ajena y escala la interrupción sin repetir la escritura', async () => {
    request
      .mockResolvedValueOnce(response([a], 'b', 'other'))
      .mockResolvedValueOnce(response())
      .mockResolvedValueOnce({ success: false, status: 503, accessInterrupted: true })
    render(<AgentExclusions {...props} phone={b} />)
    await screen.findByText(/No se pudo comprobar/)
    expect(screen.queryByText('+' + a)).toBeNull()
    click('Actualizar lista')
    await screen.findByText('Números excluidos · 0')
    click('Excluir número')
    await waitFor(() =>
      expect(props.onAccessFailure).toHaveBeenCalledWith(expect.objectContaining({ accessInterrupted: true }), {
        action: 'conversations',
      })
    )
    expect(request).toHaveBeenCalledTimes(3)
  })

  it('no anuncia éxito si la respuesta conserva la versión antigua', async () => {
    request.mockResolvedValue(response())
    render(<AgentExclusions {...props} phone={a} />)
    await screen.findByText('Números excluidos · 0')
    click('Excluir número')
    await screen.findByText(/No se pudo comprobar/)
    expect(screen.queryByText(/quedó excluido/)).toBeNull()
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('filtra localmente a 500 ms y limpia sin demoras', async () => {
    request.mockResolvedValueOnce(response(Array.from({ length: 9 }, (_, i) => '5190000000' + i)))
    render(<AgentExclusions {...props} />)
    const filter = await screen.findByLabelText('Filtrar números excluidos')
    vi.useFakeTimers()
    fireEvent.change(filter, { target: { value: '0001' } })
    act(() => vi.advanceTimersByTime(499))
    expect(screen.getByText('+' + b)).toBeVisible()
    expect(screen.getByText('Filtrando…')).toBeVisible()
    act(() => vi.advanceTimersByTime(1))
    expect(screen.queryByText('+' + b)).toBeNull()
    click('Limpiar búsqueda')
    expect(screen.getByText('+' + b)).toBeVisible()
    expect(request).toHaveBeenCalledTimes(1)
  })
})
