import { describe, expect, it } from 'vitest'
import { textSendResult } from './chatTextSend'

describe('text send confirmation', () => {
  const message = { id: 'stored', message_id: 'provider', chat_id: 'chat', device_id: 'line', status: 'delivered', is_from_me: true }
  it('accepts a receipt only for the selected conversation and line', () => {
    expect(textSendResult(200, { success: true, message }, 'chat', 'line').state).toBe('confirmed')
    expect(textSendResult(200, { success: true, message }, 'other', 'line').state).toBe('uncertain')
    expect(textSendResult(200, { success: true, message }, 'chat', 'other').state).toBe('uncertain')
  })
  it('distinguishes unavailable authorization from an unconfirmed provider outcome', () => {
    expect(textSendResult(503, { code: 'authorization_unavailable' }, 'chat', 'line')).toMatchObject({ state: 'failed', detail: expect.stringContaining('sesión') })
    for (const [status, data] of [[0, null], [502, null], [409, { code: 'send_outcome_pending' }], [200, { success: true }]] as const) {
      expect(textSendResult(status, data, 'chat', 'line').state).toBe('uncertain')
    }
  })
})
