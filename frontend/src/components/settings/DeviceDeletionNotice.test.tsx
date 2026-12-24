import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DeviceDeletionStatus } from '@/types/chat'
import { DeviceDeletionNotice } from './DeviceDeletionNotice'

const scheduled: DeviceDeletionStatus = {
  operation_id: 'qa-operation', phase: 'remote_unlinked', attempts: 1, state: 'retrying',
  can_retry: true, next_retry_at: '2026-12-24T18:00:00Z', error_code: 'whatsapp_cleanup_sql_lock',
}

afterEach(cleanup)

describe('DeviceDeletionNotice', () => {
  it('distinguishes an automatic retry from a failed deletion and keeps manual retry available', () => {
    const onRetry = vi.fn()
    const props = { deletion: scheduled, pending: false, stale: false, onRetry }
    const view = render(<DeviceDeletionNotice {...props} />)
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getByRole('status')).toHaveTextContent('WhatsApp ya está desvinculado. Clarín volverá a intentarlo automáticamente.')
    expect(view.container).not.toHaveTextContent(/whatsapp_cleanup|qa-operation|2026/)
    expect(onRetry).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    expect(onRetry).toHaveBeenCalledTimes(1)
    view.rerender(<DeviceDeletionNotice {...props} pending />)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByRole('status')).toHaveTextContent('Procesando solicitud')
    view.rerender(<DeviceDeletionNotice {...props} stale />)
    expect(view.container).toBeEmptyDOMElement()
  })

  it('shows only confirmed milestones and never claims a local detachment logged WhatsApp out', () => {
    const props = { pending: false, stale: false, onRetry: vi.fn() }
    const view = render(<DeviceDeletionNotice {...props} deletion={{ ...scheduled, state: 'queued', can_retry: false }} />)
    expect(screen.getByRole('status')).toHaveTextContent('Solicitud recibida')
    for (const phase of ['pending', 'local_detached', 'remote_unlinked'] as const) {
      view.rerender(<DeviceDeletionNotice {...props} deletion={{ ...scheduled, state: 'working', phase, can_retry: false }} />)
      expect(screen.getByRole('status')).toHaveTextContent(phase === 'pending' ? 'Desvinculando WhatsApp' : 'Finalizando en Clarín')
    }
    view.rerender(<DeviceDeletionNotice {...props} deletion={{ ...scheduled, phase: 'local_detached', can_retry: false }} />)
    expect(screen.getByRole('status')).not.toHaveTextContent('WhatsApp')
    expect(screen.queryByRole('button')).toBeNull()
    view.rerender(<DeviceDeletionNotice {...props} deletion={{ ...scheduled, state: 'paused', next_retry_at: null }} />)
    expect(screen.getByRole('alert')).toHaveTextContent('No se pudo eliminar el dispositivo.')
    expect(screen.queryByRole('status')).toBeNull()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeEnabled()
  })
})
