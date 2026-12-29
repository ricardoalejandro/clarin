import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { SocialComposer } from './SocialComposer'
import { emptyPost, type SocialDraft } from './model'
import type { Studio } from './useStudio'

afterEach(cleanup)

it('al actualizar el catálogo protege la historia del borrador y permite revisarla al recuperar la capacidad', () => {
  const draft: SocialDraft = {
    id: 'history', revision: 2, title: 'Taller', dirty: false, schedule: '', scheduled: false, files: {},
    post: { ...emptyPost('instagram'), page_id: '101', instagram_id: '301', format: 'story', media: ['https://cdn.example.org/taller.jpg'] },
  }
  const submit = vi.fn().mockResolvedValue(undefined)
  const edit = vi.fn()
  const composer = (stories: boolean) => {
    const page = { id: '101', instagram_id: '301', name: 'Nube', instagram_username: 'nube', tasks: ['CREATE_CONTENT'], instagram_stories: stories }
    const studio = {
      overview: { connections: [{ provider: 'social', generation: 'v1', can_write: true }], can_publish: true, ready: true },
      catalogs: { social: { catalog: { pages: [page] } } }, busy: new Set<string>(),
    } as unknown as Studio
    return <SocialComposer owner={{ account: 'a', user: 'u' }} draft={draft} studio={studio}
      edit={edit} submit={submit} connect={vi.fn()} create={vi.fn()} />
  }
  const view = render(composer(true))
  const review = view.getByRole('button', { name: 'Revisar' })
  const story = view.getByRole('button', { name: 'Historia' })
  expect(story.hasAttribute('disabled')).toBe(false)
  view.rerender(composer(false))
  expect(story.getAttribute('aria-pressed')).toBe('true')
  expect(story.hasAttribute('disabled')).toBe(true)
  expect(review.hasAttribute('disabled')).toBe(true)
  expect(review.getAttribute('aria-describedby')).toBe(view.getByText(/cuenta comercial/).id)
  fireEvent.click(review)
  expect(submit).not.toHaveBeenCalled()
  fireEvent.click(view.getByRole('button', { name: 'Guardar borrador' }))
  expect(submit).toHaveBeenCalledWith(expect.objectContaining({ review: false, post: draft.post }))
  view.rerender(composer(true))
  expect(view.queryByText(/cuenta comercial/)).toBeNull()
  expect(review.hasAttribute('disabled')).toBe(false)
  fireEvent.click(review)
  expect(submit).toHaveBeenLastCalledWith(expect.objectContaining({ review: true, post: draft.post }))
  expect(edit).not.toHaveBeenCalled()
})
