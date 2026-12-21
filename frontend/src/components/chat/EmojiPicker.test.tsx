import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

vi.mock('./LocalizedEmojiPicker', () => ({
  default: ({ onEmojiClick, skinTonesDisabled, autoFocusSearch }: { onEmojiClick: (value: { emoji: string }) => void; skinTonesDisabled?: boolean; autoFocusSearch?: boolean }) => (
    <div>
      <input aria-label="Buscar emoji" autoFocus={autoFocusSearch} />
      <span data-testid="skin-tones-enabled">{String(skinTonesDisabled !== true)}</span>
      <button type="button" onClick={() => onEmojiClick({ emoji: '👋🏽' })}>Elegir 👋🏽</button>
    </div>
  ),
}))

import EmojiPicker, { EmojiPickerContent } from './EmojiPicker'

afterEach(cleanup)

describe('EmojiPickerContent', () => {
  it.each([undefined, false])('preserves desktop focus unless the tray opts out (%s)', async autoFocusSearch => {
    render(<EmojiPickerContent onEmojiSelect={vi.fn()} width="100%" height="100%" autoFocusSearch={autoFocusSearch} />)
    const search = await screen.findByRole('textbox', { name: 'Buscar emoji' })
    expect(document.activeElement === search).toBe(autoFocusSearch !== false)
    search.focus()
    expect(search).toHaveFocus()
  })

  it('keeps skin tones enabled and emits the exact selected Unicode sequence', async () => {
    const onEmojiSelect = vi.fn()
    render(<EmojiPickerContent onEmojiSelect={onEmojiSelect} width={350} height={400} />)

    expect(await screen.findByTestId('skin-tones-enabled')).toHaveTextContent('true')
    fireEvent.click(screen.getByRole('button', { name: 'Elegir 👋🏽' }))
    expect(onEmojiSelect).toHaveBeenCalledWith('👋🏽')
  })
})

it('dismisses only the picker on Escape, even if the conversation listener mounted first', () => {
  const leaveChat = vi.fn()
  document.addEventListener('keydown', leaveChat)
  const { unmount } = render(<EmojiPicker onEmojiSelect={vi.fn()}><button>Ver stickers</button></EmojiPicker>)
  try {
    fireEvent.click(screen.getByRole('button', { name: /Abrir selector de emojis/ }))
    const tabs = screen.getByText('Ver stickers')
    fireEvent.keyDown(tabs, { key: 'Escape', isComposing: true })
    expect(tabs).toBeInTheDocument()
    leaveChat.mockClear()
    fireEvent.keyDown(tabs, { key: 'Escape' })
    expect(screen.queryByText('Ver stickers')).toBeNull()
    expect(leaveChat).not.toHaveBeenCalled()
  } finally {
    document.removeEventListener('keydown', leaveChat)
    unmount()
  }
})
