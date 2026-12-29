import { useState } from 'react'
import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { emptySocial, SocialComposer } from './SocialComposer'
import { emptyPost } from './model'
import type { SocialEditorDraft } from './postAdaptation'
import type { Studio } from './useStudio'

afterEach(cleanup)
const initial: SocialEditorDraft = {
  ...emptySocial(), id: 'original', reviewGeneration: 'v1', revision: 2, dirty: true, title: 'Taller',
  post: { ...emptyPost(), page_id: '101', text: 'Taller ampliado' }, scheduled: true, schedule: '2030-01-01T13:00',
}
const studio = {
  overview: { connections: [{ provider: 'social', generation: 'v2', can_write: true }], operations: [], can_publish: true, ready: true },
  catalogs: { social: { catalog: { pages: [{ id: '101', name: 'Nube', tasks: ['CREATE_CONTENT'] }] } } }, busy: new Set(),
} as unknown as Studio

it('tras renovar permite recuperar la edición sin reusar una revisión aunque la nueva cuenta vea la misma página', () => {
  const submit = vi.fn().mockResolvedValue(undefined)
  function Editor() {
    const [draft, edit] = useState(initial)
    return <SocialComposer owner={{ account: 'a', user: 'u' }} studio={studio} draft={draft}
      edit={edit} submit={submit} create={vi.fn()} connect={vi.fn()} />
  }
  const view = render(<Editor />)
  const action = (name: string) => view.getByRole('button', { name })
  expect(view.queryByRole('button', { name: 'Guardar borrador' })).toBeNull()
  expect(view.getByLabelText('Texto de la publicación')).toHaveValue('Taller ampliado')
  fireEvent.click(action('Continuar en una copia'))
  expect(view.getByRole('switch')).not.toBeChecked()
  fireEvent.click(action('Revisar'))
  expect(view.getByText(/Elige un destino autorizado/)).toBeInTheDocument()
  expect(submit).not.toHaveBeenCalled()
  fireEvent.click(action('Guardar borrador'))
  expect(submit).toHaveBeenCalledWith(expect.objectContaining({ id: expect.not.stringMatching(/^original$/), revision: 0, review: false,
    post: { ...initial.post, page_id: '' }, scheduled_at: undefined }))
})

it('un borrador sin revisión conserva el destino, la programación y la identidad tras renovar', () => {
  const submit = vi.fn().mockResolvedValue(undefined)
  const view = render(<SocialComposer owner={{ account: 'a', user: 'u' }} studio={studio} draft={{ ...initial, reviewGeneration: undefined }}
    edit={vi.fn()} submit={submit} create={vi.fn()} connect={vi.fn()} />)
  expect(view.queryByText('Continuar en una copia')).toBeNull()
  fireEvent.click(view.getByRole('button', { name: 'Guardar borrador' }))
  expect(submit).toHaveBeenCalledWith(expect.objectContaining({ id: initial.id, revision: 2, post: initial.post,
    scheduled_at: new Date(initial.schedule).toISOString(), review: false }))
})

it('recupera el carrusel en orden al elegir su segunda imagen como foto y solo revisa los archivos visibles', () => {
  const media = ['https://cdn.example.org/primera.jpg', 'https://cdn.example.org/segunda.jpg']
  const page = { id: '101', instagram_id: '301', instagram_username: 'nube', name: 'Nube', tasks: ['CREATE_CONTENT'] }
  const instagram = { ...studio, catalogs: { social: { catalog: { pages: [page] } } } } as unknown as Studio
  const submit = vi.fn().mockResolvedValue(undefined)
  function Editor() {
    const [draft, edit] = useState<SocialEditorDraft>({
      ...emptySocial('instagram'), post: { ...emptyPost('instagram'), format: 'carousel', page_id: '101', instagram_id: '301', media },
    })
    return <SocialComposer owner={{ account: 'a', user: 'u' }} studio={instagram} draft={draft}
      edit={edit} submit={submit} create={vi.fn()} connect={vi.fn()} />
  }
  const view = render(<Editor />)
  const click = (name: string) => fireEvent.click(view.getByRole('button', { name }))
  click('Foto')
  fireEvent.change(view.getByLabelText('URL de archivo 1'), { target: { value: media[1] } })
  click('Guardar borrador')
  expect(submit.mock.calls[0][0]).toMatchObject({ review: false, post: { format: 'photo', media: [media[1]] } })
  click('Carrusel')
  expect(view.getByLabelText('URL de archivo 1')).toHaveValue(media[0])
  expect(view.getByLabelText('URL de archivo 2')).toHaveValue(media[1])
  click('Revisar')
  expect(submit.mock.calls[1][0]).toMatchObject({ review: true, post: { format: 'carousel', media } })
  click('Foto')
  expect(view.getByLabelText('URL de archivo 1')).toHaveValue(media[1])
  expect(view.queryByLabelText('URL de archivo 2')).toBeNull()
  click('Carrusel')
  fireEvent.change(view.getByLabelText('URL de archivo 1'), { target: { value: media[1] } })
  click('Revisar')
  expect(view.getByText(/repetido/)).toBeInTheDocument()
  expect(submit).toHaveBeenCalledTimes(2)
})
