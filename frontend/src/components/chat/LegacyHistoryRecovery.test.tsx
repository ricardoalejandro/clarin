import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import LeadDetailPanel from '@/components/LeadDetailPanel'
import type { Lead } from '@/types/contact'

vi.mock('@/components/tags/CanonicalContactTags', () => ({ default: () => null }))
vi.mock('@/components/ObservationHistoryModal', () => ({ default: () => null }))
vi.mock('@/components/TaskList', () => ({ default: () => null }))
vi.mock('@/components/TaskFormModal', () => ({ default: () => null }))
vi.mock('@/components/GenerateDocumentModal', () => ({ default: () => null }))
vi.mock('@/components/ContactAvatarControl', () => ({ default: () => null }))

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('leaves one recovery action in Chats and explains missing history elsewhere without creating a chat', async () => {
  const lead = { id: 'example', contact_id: 'contact', name: 'Prueba', phone: '155500001', jid: '', tags: [], structured_tags: [], status: 'open', created_at: '', updated_at: '' } as unknown as Lead
  const requests = vi.fn(async (_url: string) => new Response(JSON.stringify({ success: true, chat: null })))
  vi.stubGlobal('fetch', requests)
  const props = { lead, onLeadChange: vi.fn(), onClose: vi.fn(), hideHeader: true, hideIdentity: true, hideCommercialSummary: true, hideTasks: true, hideNotes: true, hideObservations: true }
  const { rerender } = render(<LeadDetailPanel {...props} hideWhatsApp />)
  const action = { name: 'Recuperar mensajes anteriores' }
  expect(screen.queryByRole('button', action)).toBeNull()
  rerender(<LeadDetailPanel {...props} readOnly />)
  expect(screen.queryByRole('button', action)).toBeNull()
  rerender(<LeadDetailPanel {...props} />)
  fireEvent.click(screen.getByRole('button', action))
  expect(await screen.findByRole('alert')).toHaveTextContent('Elige la conversación desde Chats')
  expect(requests.mock.calls.filter(([url]) => url.startsWith('/api/chats/'))).toEqual([['/api/chats/find-by-phone/155500001', expect.anything()]])
})
