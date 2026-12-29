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
