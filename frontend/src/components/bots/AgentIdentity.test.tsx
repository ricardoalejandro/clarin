import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { CharacterPicker, characters, type Character } from './AgentIdentity'
import { blankProfile, profileDiffers, type Profile } from './botStudio'
import { validProposal, selectedProfile } from './designProposal'
import { Avatar } from './BotFields'

afterEach(cleanup)
function Form() {
  const [p, setProfile] = useState<Profile>({ ...blankProfile, name: 'Ana María' })
  return (
    <>
      <CharacterPicker profile={p} change={(change) => setProfile({ ...p, ...change })} />
      <div data-testid="active">
        <Avatar name={p.name} avatar={p.avatar} small />
      </div>
    </>
  )
}

describe('Identidad del agente', () => {
  it('conserva los avatares existentes y mantiene los gráficos aislados si se repite el personaje', () => {
    const { container } = render(<Form />)
    expect(Object.keys(characters)).toEqual(['fox', 'panda', 'owl', 'cat', 'penguin', 'robot', 'bunny', 'axolotl', 'dragon'])
    const active = screen.getByTestId('active')
    for (const [id, [label]] of Object.entries(characters)) {
      const button = screen.getByRole('button', { name: label })
      expect(button).toHaveAttribute('title', label)
      fireEvent.click(button)
      expect(button).toHaveAttribute('aria-pressed', 'true')
      expect(container.querySelectorAll('[aria-pressed="true"]')).toHaveLength(1)
      const portrait = active.querySelector('svg')
      expect(portrait).toHaveAttribute('data-character', id)
      expect(portrait).toHaveAttribute('aria-hidden', 'true')
      const ids = Array.from(container.querySelectorAll('[id]'), (e) => e.id)
      expect(new Set(ids).size).toBe(ids.length)
      expect(container.querySelector('image,foreignObject,script')).toBeNull()
    }
    fireEvent.click(screen.getByRole('button', { name: 'Iniciales' }))
    expect(active).toHaveTextContent('AM')
  })
  it('navega con flechas sin confirmar acciones al mover el foco', () => {
    render(<Form />)
    const first = screen.getByRole('button', { name: 'Iniciales' })
    first.focus()
    fireEvent.keyDown(first, { key: 'ArrowRight' })
    const fox = screen.getByRole('button', { name: 'Zorro' })
    expect(fox).toHaveFocus()
    fireEvent.keyDown(fox, { key: 'End' })
    expect(screen.getByRole('button', { name: 'Dragón' })).toHaveFocus()
    expect(first).toHaveAttribute('aria-pressed', 'true')
  })
  it('preserva el personaje al aplicar propuestas y evita sustituirlo desde el diseñador', () => {
    for (const avatar of Object.keys(characters) as Character[]) {
      const original = { ...blankProfile, avatar }
      const next = { ...original, name: 'Luna' }
      expect(profileDiffers(original, blankProfile)).toBe(true)
      expect(validProposal({ profile: next, message: 'Prueba' }, original)).toBe(true)
      expect(validProposal({ profile: { ...next, avatar: 'initials' }, message: 'Prueba' }, original)).toBe(false)
      expect(selectedProfile(original, next, new Set(['name'])).avatar).toBe(avatar)
    }
  })
  it('muestra iniciales ante valores desconocidos sin insertar recursos externos', () => {
    render(<Avatar name="Ana María" avatar={'https://example.invalid/pic.svg' as Character} />)
    expect(screen.getByText('AM')).toBeVisible()
    expect(document.querySelector('svg,img')).toBeNull()
  })
})
