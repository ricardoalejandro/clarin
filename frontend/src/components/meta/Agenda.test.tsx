import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { Agenda } from './Agenda'
import type { OpList, Operation } from './model'

vi.mock('@/lib/api', () => ({ api: vi.fn() }))

afterEach(() => { cleanup(); vi.restoreAllMocks() })

it('keeps the visible day as the button name and describes the full date and number of posts', async () => {
  const now = new Date(2026, 11, 30, 10)
  vi.spyOn(Date, 'now').mockReturnValue(now.getTime())
  const scheduled = new Date(2026, 11, 31, 9).toISOString()
  const post: Operation = {
    id: 'scheduled', provider: 'social', action: 'publish', mode: 'publish', title: 'Invitación',
    scheduled_at: scheduled, state: 'scheduled', revision: 1, created_at: now.toISOString(), updated_at: now.toISOString(),
  }
  vi.mocked(api<OpList>).mockResolvedValueOnce({ success: true, data: { operations: [post], has_more: false } })
  const view = render(<Agenda owner={{ account: 'a', user: 'u' }} operations={[]} refresh={0}
    open={vi.fn()} busy={false} checkAccess={() => true} />)
  const thursday = view.getByRole('button', { name: /jue\s+31/i })
  await waitFor(() => expect(thursday).toHaveAccessibleDescription(/jueves.*31 de diciembre.*1 publicación programada/))
  const friday = view.getByRole('button', { name: /vie\s+1$/i })
  expect(friday).toHaveAccessibleDescription(/viernes.*1 de enero.*0 publicaciones programadas/)
  fireEvent.click(friday)
  expect(friday).toHaveAttribute('aria-pressed', 'true')
  expect(view.queryByText('Invitación')).toBeNull()
  fireEvent.click(thursday)
  expect(view.getByText('Invitación')).toBeVisible()
})
