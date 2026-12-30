import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import type { Snapshot } from './botStudio'
import { useBotWorkspace } from './useBotWorkspace'

vi.mock('@/lib/api', () => ({ api: vi.fn() }))

const request = vi.mocked(api)
const trial = { action: 'test', path: '/bot/test', method: 'POST', data: { question: '¿Abren hoy?' } } as const
const snapshot = (trials: number): Snapshot => ({
  account_id: 'a', model: 'gpt-6-luna', encryption_ready: true, account_limit: 1000, max_bots: 20, trial_limit: 50,
  state: { key_revision: 1, configured: true, requests: trials, trials, lines: [], bots: [] },
})

async function workspace() {
  request.mockResolvedValueOnce({ success: true, data: snapshot(1), status: 200 })
  const { result } = renderHook(() => useBotWorkspace('a', 'u'))
  await waitFor(() => expect(result.current.busy).toBeNull())
  return result
}

afterEach(() => { cleanup(); request.mockReset() })

describe('Recuperación del acceso a Bots', () => {
  const portal = { success: false, status: 503, accessInterrupted: true }
  const limits = { action: 'limits', path: '/limits', method: 'PUT', data: { confirmed: true, revision: 0 } } as const

  it.each([
    { success: true, status: 200, data: { success: true, account_id: 'b' } },
    { success: true, status: 200, data: { success: false, account_id: 'a' } },
    { success: false, status: 409 },
    { success: false, status: 502 },
  ])('bloquea escrituras de límites al recibir una respuesta inesperada o en conflicto (%j)', async response => {
    const state = await workspace()
    request.mockResolvedValueOnce(response)
    await act(async () => { expect(await state.current.mutate(limits)).toBeUndefined() })
    expect(state.current.stale).toBe(true)
    await act(async () => { expect(await state.current.mutate(limits)).toBeUndefined() })
    expect(request).toHaveBeenCalledTimes(2)
    expect(state.current.snapshot).toEqual(snapshot(1))
  })

  it('respeta el rechazo de autorización y no repite cambios de límites', async () => {
    const state = await workspace()
    request.mockResolvedValueOnce({ success: false, status: 401 })
    await act(async () => { expect(await state.current.mutate(limits)).toBeUndefined() })
    expect(state.current.denied).toBe(true)
    expect(state.current.snapshot).toBeUndefined()
    await act(async () => { expect(await state.current.mutate(limits)).toBeUndefined() })
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('espera datos de la cuenta original sin reenviar la pregunta ni sustituir la acción pendiente', async () => {
    const state = await workspace()
    request.mockResolvedValueOnce(portal)
      .mockResolvedValueOnce(portal)
      .mockResolvedValueOnce({ success: true, status: 200, data: { ...snapshot(30), account_id: 'b' } })
      .mockResolvedValueOnce({ success: true, status: 200, data: snapshot(2) })

    await act(async () => { expect(await state.current.mutate(trial)).toBeUndefined() })
    expect(request).toHaveBeenCalledTimes(2)
    for (let attempt = 0; attempt < 2; attempt++) {
      await act(async () => { expect(await state.current.load()).toBeUndefined() })
      expect(state.current.interrupted).toStrictEqual({ action: 'test' })
      expect(state.current.denied).toBe(false)
      expect(state.current.stale).toBe(true)
      expect(state.current.snapshot).toEqual(snapshot(1))
      await act(async () => { expect(await state.current.mutate(trial)).toBeUndefined() })
    }

    await act(async () => { expect(await state.current.load()).toEqual(snapshot(2)) })
    expect(state.current.interrupted).toBeUndefined()
    expect(state.current.stale).toBe(false)
    expect(state.current.error).toBe('')
    expect(request.mock.calls.map(([, options]) => options?.method || 'GET')).toEqual(['GET', 'POST', 'GET', 'GET', 'GET'])
    for (const [, options] of request.mock.calls) expect(options).toMatchObject({
      verifyAccess: true, cache: 'no-store', headers: { 'X-Requested-With': 'Clarin-Bots-a-u' },
    })
  })

  it('conserva solo el identificador del borrador guardado si falla la lectura posterior', async () => {
    const state = await workspace()
    const save = { action: 'save', path: '', method: 'POST', data: { profile: { name: 'Mi borrador' } } } as const
    request.mockResolvedValueOnce({ success: true, status: 200, data: { bot_id: 'nuevo' } })
      .mockResolvedValueOnce(portal)
      .mockResolvedValueOnce(portal)
    await act(async () => { await state.current.mutate(save) })
    await act(async () => { await state.current.load() })
    expect(state.current.interrupted).toStrictEqual({ action: 'save', savedId: 'nuevo' })
    expect(request.mock.calls.map(([, options]) => options?.method || 'GET')).toEqual(['GET', 'POST', 'GET', 'GET'])
  })

  it('elimina los datos y bloquea la edición si Clarín deniega la comprobación posterior', async () => {
    const state = await workspace()
    request.mockResolvedValueOnce(portal).mockResolvedValueOnce({ success: false, status: 403, error: 'Sin permiso' })
    const key = { action: 'key', method: 'PUT', path: '/openai', data: { key: 'clave de prueba' } } as const
    await act(async () => { await state.current.mutate(key) })
    expect(state.current.interrupted).toStrictEqual({ action: 'key' })
    await act(async () => { await state.current.load() })
    expect(state.current.interrupted).toBeUndefined()
    expect(state.current.denied).toBe(true)
    expect(state.current.snapshot).toBeUndefined()
    expect(state.current.error).toBe('Sin permiso')
    await act(async () => { expect(await state.current.mutate(key)).toBeUndefined() })
    expect(request).toHaveBeenCalledTimes(3)
  })
})

describe('Fallos de la consulta privada', () => {
  const reason = 'No se pudo conectar con OpenAI.'
  it.each([
    { success: false, status: 502, error: 'Error 502' },
    // An empty HTTP body has no data and may be marked success by the API adapter.
    { success: true, status: 502, data: undefined },
    { success: false, status: 424, error: reason, data: { success: false, error: reason } },
  ])('actualiza el consumo una vez sin duplicar avisos ni consultas ($status, success=$success)', async failure => {
    const workspaceState = await workspace()
    request.mockResolvedValueOnce(failure).mockResolvedValueOnce({ success: true, status: 200, data: snapshot(2) })
    await act(async () => {
      const response = await workspaceState.current.mutate(trial)
      expect(response?.trialError).toMatch(failure.status === 424 ? reason : /No se pudo confirmar/)
    })
    expect(workspaceState.current.snapshot?.state.trials).toBe(2)
    expect(workspaceState.current.error).toBe('')
    expect(workspaceState.current.stale).toBe(false)
    expect(request.mock.calls.map(([url, options]) => [url, options?.method || 'GET'])).toEqual([
      ['/api/ai-bots', 'GET'], ['/api/ai-bots/bot/test', 'POST'], ['/api/ai-bots', 'GET'],
    ])
  })

  it('pide actualizar si no se pudo verificar el consumo en la cuenta', async () => {
    const workspaceState = await workspace()
    request.mockResolvedValueOnce({ success: false, status: 502 }).mockResolvedValueOnce({ success: false, status: 503 })
    await act(async () => { expect(await workspaceState.current.mutate(trial)).toBeUndefined() })
    expect(workspaceState.current.stale).toBe(true)
    expect(workspaceState.current.error).toContain('Actualiza los datos')
    expect(request).toHaveBeenCalledTimes(3)
  })
})
