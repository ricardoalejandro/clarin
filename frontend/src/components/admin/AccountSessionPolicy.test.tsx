import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiPut, getOnlineSessionTiming } from '@/lib/api'
import { AccountSessionPolicy } from './AccountSessionPolicy'

vi.mock('@/lib/api', () => ({ apiPut: vi.fn(), getOnlineSessionTiming: vi.fn(() => null), subscribeOnlineSessionNotice: vi.fn(() => () => {}) }))
afterEach(() => { cleanup(); vi.mocked(getOnlineSessionTiming).mockReturnValue(null) })

describe('AccountSessionPolicy', () => {
  it('validates minutes and saves only the target account policy', async () => {
    const save = vi.mocked(apiPut)
    save.mockResolvedValue({ success: true, data: { session_idle_timeout_minutes: 120, trusted_session_idle_timeout_minutes: 10080 } })
    const onSaved = vi.fn()
    render(<AccountSessionPolicy trustedMinutes={10080} accountId="account-a" minutes={30} disabled={false} onBusyChange={vi.fn()} onSaved={onSaved} />)
    const input = screen.getByRole('textbox', { name: /Cerrar por inactividad/ })
    const button = screen.getByRole('button', { name: 'Guardar plazo' })
    expect(button).toBeDisabled()
    fireEvent.change(input, { target: { value: '4' } })
    fireEvent.click(button)
    expect(screen.getByRole('alert')).toHaveTextContent('entre 5 y 1440 minutos')
    expect(save).not.toHaveBeenCalled()
    fireEvent.change(input, { target: { value: '120' } })
    fireEvent.click(button)
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(120, 10080))
    expect(save).toHaveBeenCalledWith('/api/admin/accounts/account-a/session-policy', { session_idle_timeout_minutes: 120 })
    expect(screen.getByRole('status')).toHaveTextContent('guardado')
    expect(screen.getByRole('status')).toHaveTextContent('las sesiones abiertas conservan su plazo actual')
  })

  it('lets a global administrator disable trust without changing the shared deadline', async () => {
    const save = vi.mocked(apiPut)
    save.mockClear()
    save.mockResolvedValue({ success: true, data: { session_idle_timeout_minutes: 30, trusted_session_idle_timeout_minutes: 0 } })
    const onSaved = vi.fn()
    render(<AccountSessionPolicy accountId="b" minutes={30} trustedMinutes={10080} disabled={false} onBusyChange={vi.fn()} onSaved={onSaved} />)
    const input = screen.getByRole('textbox', { name: /De confianza/ })
    const submit = screen.getByRole('button', { name: 'Guardar plazo' })
    expect(input).toHaveValue('10080')
    fireEvent.change(input, { target: { value: '43201' } })
    fireEvent.click(submit)
    expect(screen.getByRole('alert')).toHaveTextContent('entre 5 y 43200')
    expect(save).not.toHaveBeenCalled()
    fireEvent.change(input, { target: { value: '0' } })
    fireEvent.click(submit)
    expect(save).toHaveBeenCalledWith('/api/admin/accounts/b/session-policy', { session_idle_timeout_minutes: 30, trusted_session_idle_timeout_minutes: 0 })
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(30, 0))
  })

  it('accepts the full personal-device window while retaining the shared cutoff', async () => {
    const save = vi.mocked(apiPut)
    save.mockClear()
    save.mockResolvedValue({ success: true, data: { session_idle_timeout_minutes: 20, trusted_session_idle_timeout_minutes: 43200 } })
    const onSaved = vi.fn()
    render(<AccountSessionPolicy accountId="c" minutes={20} trustedMinutes={10080} disabled={false} onBusyChange={vi.fn()} onSaved={onSaved} />)
    fireEvent.change(screen.getByRole('textbox', { name: /De confianza/ }), { target: { value: '43200' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar plazo' }))
    expect(save).toHaveBeenCalledWith('/api/admin/accounts/c/session-policy', { session_idle_timeout_minutes: 20, trusted_session_idle_timeout_minutes: 43200 })
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(20, 43200))
  })

  it('shows the effective current session separately without exposing another account session', () => {
    vi.mocked(getOnlineSessionTiming).mockReturnValue({ session: { account_id: 'account-a', idle_timeout_minutes: 30, scope: 'safe-correlation', server_now: '2026-11-14T12:00:00Z', idle_expires_at: '2026-11-14T12:30:00Z', absolute_expires_at: '2026-11-21T12:00:00Z' }, deadlineAt: Date.parse('2026-11-14T12:30:00Z') })
    const { rerender } = render(<AccountSessionPolicy trustedMinutes={10080} accountId="account-a" minutes={180} disabled={false} onBusyChange={vi.fn()} onSaved={vi.fn()} />)
    expect(screen.getByText('180 minutos por inactividad')).toBeInTheDocument()
    expect(screen.getByText('30 minutos por inactividad')).toBeInTheDocument()
    expect(screen.getByText(/El plazo configurado es diferente/)).toBeInTheDocument()
    rerender(<AccountSessionPolicy trustedMinutes={10080} accountId="account-b" minutes={120} disabled={false} onBusyChange={vi.fn()} onSaved={vi.fn()} />)
    expect(screen.queryByText('Plazo efectivo de esta sesión')).not.toBeInTheDocument()
  })
})
