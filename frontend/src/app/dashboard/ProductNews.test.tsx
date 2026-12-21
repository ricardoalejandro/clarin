import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Users } from 'lucide-react'
import { ProductNews } from './ProductNews'
import { DashboardNavItem, sidebarHintPosition } from './DashboardNavItem'
import { parseChangelog } from './useChangelog'

afterEach(cleanup)

describe('Novedades de Clarín', () => {
  const props = () => ({ version: '1.0.70', build: 'qa', onClose: vi.fn(), onLoad: vi.fn() })
  const sections = parseChangelog('## 2026-12-21 · v1.0.70\n### Grupos\n- Toca el nombre de <Ana>')

  it('opens an accessible summary, renders plain text and supports keyboard dismissal', () => {
    const actions = props()
    render(<ProductNews changelog={{ phase: 'ready', summary: true, sections }} {...actions} />)
    expect(screen.getByRole('dialog', { name: 'Lo nuevo en Clarín' })).toHaveAttribute('aria-modal', 'true')
    expect(screen.getByRole('button', { name: 'Cerrar novedades' })).toHaveFocus()
    expect(screen.getByText('Toca el nombre de <Ana>')).toBeVisible()
    expect(screen.queryByText(/Compilación|Historial técnico/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Ver historial' }))
    expect(actions.onLoad).toHaveBeenCalledOnce()
    fireEvent.keyDown(document, { key: 'Escape' })
    fireEvent.click(screen.getByRole('button', { name: 'Entendido' }))
    expect(actions.onClose).toHaveBeenCalledTimes(2)
  })

  it('shows version and date, with an optional technical archive only by request', () => {
    const technical = parseChangelog('## 2026-10-02\n### Cambios técnicos\n- API')
    render(<ProductNews changelog={{ phase: 'ready', sections, technical }} {...props()} />)
    expect(screen.getByText(/v1\.0\.70 · .*diciembre/)).toBeVisible()
    expect(screen.getByText('Compilación qa')).toBeVisible()
    expect(screen.queryByText('API')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Historial técnico' }))
    expect(screen.getByText('API')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Novedades' }))
    expect(screen.getByText('Grupos')).toBeVisible()
  })

  it('names collapsed icons, labels the active link and hides hints on escape and scrolling', () => {
    const item = { label: 'Contactos', desc: 'Busca a una persona', href: '/dashboard/contacts', icon: Users }
    render(<DashboardNavItem item={item} active collapsed onClick={vi.fn()} />)
    const link = screen.getByRole('link', { name: 'Contactos' })
    expect(link).toHaveAttribute('aria-current', 'page')
    fireEvent.focus(link)
    expect(screen.getByRole('tooltip')).toHaveTextContent(item.desc)
    fireEvent.keyDown(link, { key: 'Escape' })
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
    fireEvent.pointerEnter(link)
    expect(screen.getByRole('tooltip')).toHaveTextContent(item.desc)
    fireEvent.scroll(window)
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
  })

  it('bounds a hint near both edges of the viewport', () => {
    const hint = new DOMRect(0, 0, 200, 60)
    expect(sidebarHintPosition(new DOMRect(8, 0, 40, 40), hint, 320, 600)).toEqual({ left: 60, top: 8 })
    expect(sidebarHintPosition(new DOMRect(8, 560, 40, 40), hint, 240, 600)).toEqual({ left: 32, top: 532 })
  })
})
