import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ContactMemberships from './ContactMemberships'

const mockApi = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({ api: mockApi, subscribeWebSocket: () => () => {} }))
const current = {
  event_id: 'course', participant_id: 'member', name: 'Taller', status: 'active', stage_id: 'first',
  stages: [{id:'first', name:'Invitados'}, {id:'second', name:'Confirmados'}],
}
const data = { success: true, data: { success: true, has_more: false, memberships: [
  current, { ...current, participant_id: 'former', name: 'Anterior', status: 'completed' },
] } }
afterEach(() => { mockApi.mockReset(); cleanup() })

it('reflects a move immediately, targets the participant, and restores the confirmed stage after failure', async () => {
  let finish!: (value: unknown) => void
  mockApi.mockResolvedValue(data).mockResolvedValueOnce(data).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  render(<ContactMemberships contactId="person" tagKey="A" />)
  const stage = await screen.findByLabelText('Etapa de Taller')
  expect(screen.queryByLabelText('Etapa de Anterior')).toBeNull()
  expect(screen.getByText('Finalizado')).toBeVisible()
  fireEvent.change(stage, {target:{value:'second'}})
  expect(stage).toHaveValue('second')
  expect(mockApi).toHaveBeenCalledWith('/api/events/course/participants/member/stage', expect.objectContaining({
    method:'PATCH',body:JSON.stringify({stage_id:'second'}),
  }))
  await act(async () => finish({ success: false, error: 'El evento finalizó' }))
  await waitFor(() => expect(stage).toHaveValue('first'))
  expect(screen.getByRole('alert')).toHaveTextContent('El evento finalizó')
})

it('ignores a superseded membership request when tags change', async () => {
  let finish!: (value: unknown) => void
  mockApi.mockImplementationOnce(() => new Promise(resolve => { finish = resolve })).mockResolvedValue({success:true,data:{success:true,memberships:[]}})
  const view = render(<ContactMemberships contactId="person" tagKey="A" />)
  view.rerender(<ContactMemberships contactId="person" tagKey="B" />)
  await act(async () => finish(data))
  expect(mockApi.mock.calls[0][1].signal.aborted).toBe(true)
  expect(screen.queryByText('Taller')).toBeNull()
})
