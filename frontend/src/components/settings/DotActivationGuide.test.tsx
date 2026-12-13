import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { DotActivationGuide } from './DotActivationGuide'
import type { Connection } from './accountMCP'

const assistant: Connection = {
  id: 'private-id', name: 'Mi asistente', status: 'active', allow_send: true, send_only: true,
  oauth_redirect_uri: 'https://chatgpt.com/connector/oauth/private-redirect',
  events_enabled: true, events_status: 'pending', events_revision: 1,
  events_authorized_phone: '+12025550199', sender_phone: '+12025550101',
}

const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
function mockCopy(writeText: (text: string) => Promise<void>) {
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
}

afterEach(() => {
  cleanup()
  if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
  else Reflect.deleteProperty(navigator, 'clipboard')
  vi.unstubAllGlobals()
})

it('guides activation without transmitting the connection, personal data or untrusted names to Dot', async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  mockCopy(write)
  const refresh = vi.fn()
  const fetch = vi.fn()
  vi.stubGlobal('fetch', fetch)
  const { rerender } = render(<DotActivationGuide connection={assistant} onRefresh={refresh} />)
  expect(screen.getByText(/Falta que Dot se suscriba/)).toBeInTheDocument()
  expect(screen.getByText(assistant.name)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /Complementos de ChatGPT/ })).toHaveAttribute('href', 'https://chatgpt.com/plugins')
  const message = screen.getByText(/suscríbete a los mensajes nuevos/).textContent
  expect(message).toContain('solo en ese mismo chat')
  expect(message).not.toMatch(/1202555|private-|Mi asistente|https:/)
  fireEvent.click(screen.getByRole('button', { name: 'Copiar mensaje' }))
  expect(await screen.findByText('Mensaje copiado')).toBeInTheDocument()
  expect(write).toHaveBeenCalledExactlyOnceWith(message)
  expect(fetch).not.toHaveBeenCalled()
  expect(refresh).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'Comprobar suscripción' }))
  expect(refresh).toHaveBeenCalledTimes(1)
  rerender(<DotActivationGuide connection={assistant} onRefresh={refresh} refreshing />)
  expect(screen.getByRole('button', { name: 'Comprobando…' })).toBeDisabled()
  expect(screen.queryByText(/Suscripción activa/)).toBeNull()
  rerender(<DotActivationGuide connection={{ ...assistant, events_status: 'active' }} onRefresh={refresh} />)
  expect(screen.getByText(/Suscripción activa/)).toBeInTheDocument()
  expect(screen.getByText(/Hola, Dot/).parentElement).toHaveTextContent(/··· 199.*··· 101/)
  expect(screen.queryByText(/1202555/)).toBeNull()
  expect(screen.queryByRole('button', { name: 'Copiar mensaje' })).toBeNull()
})

it('offers manual copying when clipboard access fails and ignores late results across revisions', async () => {
  mockCopy(vi.fn().mockRejectedValue(new Error('private-error')))
  const { rerender } = render(<DotActivationGuide connection={assistant} />)
  fireEvent.click(screen.getByRole('button', { name: 'Copiar mensaje' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(/cópialo manualmente/)
  expect(screen.queryByText(/private-error/)).toBeNull()
  let finish!: () => void
  mockCopy(() => new Promise<void>(resolve => { finish = resolve }))
  fireEvent.click(screen.getByRole('button', { name: 'Copiar mensaje' }))
  expect(screen.getByRole('button', { name: 'Copiando…' })).toBeDisabled()
  rerender(<DotActivationGuide connection={{ ...assistant, events_revision: 2 }} />)
  await act(async () => finish())
  expect(screen.getByRole('button', { name: 'Copiar mensaje' })).toBeEnabled()
  expect(screen.queryByText('Mensaje copiado')).toBeNull()
})

it('keeps the message available during disconnection without exposing delivery details or claiming success', () => {
  const { rerender } = render(<DotActivationGuide connection={{ ...assistant, events_status: 'active' }} lineConnected={false} />)
  expect(screen.getByText(/Vuelve a conectarla en Dispositivos/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Copiar mensaje' })).toBeEnabled()
  expect(screen.queryByText(/Suscripción activa/)).toBeNull()
  rerender(<DotActivationGuide connection={{ ...assistant, events_status: 'error', events_last_error: 'private-callback' }} />)
  expect(screen.getByText(/La recepción no está disponible/)).toBeInTheDocument()
  expect(screen.queryByText(/private-callback/)).toBeNull()
  fireEvent.click(screen.getByText('¿Sigue pendiente?'))
  expect(screen.getByText('mcp:events')).toBeVisible()
  expect(screen.getByText(/detén la suscripción anterior/)).toBeVisible()
})

it('does not offer activation when events are disabled or the connection is inactive or read-only', () => {
  const { container, rerender } = render(<DotActivationGuide connection={{ ...assistant, events_enabled: false }} />)
  expect(container).toBeEmptyDOMElement()
  for (const patch of [{ status: 'blocked' }, { status: 'revoked' }, { allow_send: false }]) {
    rerender(<DotActivationGuide connection={{ ...assistant, ...patch, events_status: 'active' }} />)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.queryByText(/Suscripción activa/)).toBeNull()
  }
})
