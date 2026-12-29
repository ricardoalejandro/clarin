import { cleanup, fireEvent, render, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { CloudSections } from './CloudSections'

afterEach(cleanup)

it('keeps the section name and keyboard focus stable while totals change', () => {
  const onSelect = vi.fn()
  const view = render(<CloudSections active="Números" onSelect={onSelect} lines={1} templates={0} />)
  const controls = within(view.getByRole('navigation', { name: 'Secciones de WhatsApp' }))
  const templates = controls.getByRole('button', { name: 'Plantillas' })
  expect(templates).toHaveAccessibleDescription('Total 0')
  expect(controls.getByRole('button', { name: 'Números' })).toHaveAttribute('aria-pressed', 'true')
  expect(controls.getByRole('button', { name: 'Actividad' })).not.toHaveAttribute('aria-describedby')
  templates.focus()
  fireEvent.click(templates)
  expect(onSelect).toHaveBeenCalledWith('Plantillas')
  view.rerender(<CloudSections active="Plantillas" onSelect={onSelect} lines={1} templates={2} />)
  expect(templates).toHaveAccessibleDescription('Total 2')
  expect(templates).toHaveAccessibleName('Plantillas')
  expect(templates).toHaveAttribute('aria-pressed', 'true')
  expect(templates).toHaveFocus()
})
