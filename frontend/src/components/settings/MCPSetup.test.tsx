// @vitest-environment-options {"url":"https://clarin.naperu.cloud/"}
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { ConnectionSetup, isMCPPreview, RegisterFields } from './MCPSetup'

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('offers the real OAuth fields only on the canonical installation', () => {
  expect(isMCPPreview('https://clarin.naperu.cloud')).toBe(false)
  expect(isMCPPreview('https://clarin.naperu.cloud.example.org')).toBe(true)
  expect(isMCPPreview('http://localhost:3001')).toBe(true)
  render(<RegisterFields name="" redirect="" onName={vi.fn()} onRedirect={vi.fn()} invalid={false}/>)
  expect(screen.queryByRole('button',{name:'Usar URL de ejemplo'})).toBeNull()
  expect(screen.getByText('https://clarin.naperu.cloud/mcp')).toBeVisible()
  expect(screen.getByRole('link',{name:/Complementos de ChatGPT/})).toHaveAttribute('rel','noopener noreferrer')
})

it('offers manual copying and folds OAuth details without exposing the callback', async () => {
  vi.stubGlobal('navigator',{clipboard:{writeText:vi.fn().mockRejectedValue(new Error('denied'))}})
  render(<ConnectionSetup connection={{id:'client', name:'Asistente', status:'active',allow_send:true,send_only:true,oauth_redirect_uri:'https://chatgpt.com/connector/oauth/fixture'}}
    session={false} locked={false} onRefresh={vi.fn()}/>)
  expect(screen.getByText(/deja vacío el secreto/)).toBeVisible()
  expect(screen.getByText('mcp:send')).toBeVisible()
  expect(screen.queryByText(/connector\/oauth/)).toBeNull()
  fireEvent.click(screen.getByRole('button',{name:'Copiar Permisos de ChatGPT'}))
  expect(await screen.findByText(/Copia el texto seleccionado/)).toBeVisible()
  expect(window.getSelection()?.toString()).toBe('mcp:send')
})
