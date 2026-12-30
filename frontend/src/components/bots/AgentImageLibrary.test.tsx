import { useState } from 'react'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, apiBlob } from '@/lib/api'
import { AgentArticles } from './AgentAgenda'
import { ImageThumb } from './AgentImageLibrary'
import { libraryPath, uploadProblem } from './agentImages'
import { blankProfile, profileDiffers, sameAgenda, type Profile } from './botStudio'
import { validProposal } from './designProposal'

vi.mock('@/lib/api', () => ({ api: vi.fn(), apiBlob: vi.fn() }))
const request = vi.mocked(api)
const blob = vi.mocked(apiBlob)
const account = 'qa-1',
  user = 'user-1'
const image = { id: 'bd65cf60-64fb-45b8-b1a3-bcc066febd22', name: 'Taller_2027.png', size: 357, thumbnail: 'YWFhYQ==' }
const pic = { id: 'article', image_id: image.id, title: 'Curso', text: 'Clase de verano' }
const initial = { ...blankProfile, model: 'gpt-6.1-terra', articles: [pic] }
const reply = (data: Record<string, unknown>) => ({ success: true, data: { account_id: account, ...data } })
const button = (name: string | RegExp) => screen.getByRole('button', { name })
function Editor({ accountID = account, profile = initial as Profile, compact = true }) {
  const [current, setCurrent] = useState<Profile>(profile)
  return (
    <>
      <AgentArticles
        profile={current}
        account={accountID}
        user={user}
        keyRevision={3}
        imagesOnly={compact}
        onChange={(patch) => setCurrent({ ...current, ...patch })}
      />
      <output data-testid="saved">{JSON.stringify(current.articles)}</output>
    </>
  )
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
  vi.restoreAllMocks()
})
describe('Imágenes de agentes', () => {
  it('carga solo al abrir, reutiliza una imagen y guarda la indicación en la ficha sin tocar el texto permanente', async () => {
    request.mockResolvedValueOnce(reply({ images: [] })).mockResolvedValueOnce(reply({ image, existing: true }))
    render(<Editor profile={{ ...blankProfile }} />)
    expect(request).not.toHaveBeenCalled()
    fireEvent.click(button('Añadir imagen'))
    expect(await screen.findByText(/Aquí podrás reutilizar/)).toBeVisible()
    const file = new File(['hola'], 'Taller_2027.png', { type: 'image/png' })
    fireEvent.change(screen.getByLabelText('Archivo de imagen'), { target: { files: [file] } })
    await screen.findByText(/Ya estaba guardada/)
    expect(request).toHaveBeenNthCalledWith(
      2,
      libraryPath,
      expect.objectContaining({
        body: expect.any(FormData),
        method: 'POST',
        headers: { 'X-Requested-With': 'Clarin-Bots-qa-1-user-1' },
      })
    )
    fireEvent.click(button('Usar imagen'))
    expect(screen.getByLabelText('Título de la ficha')).toHaveValue('Taller 2027')
    fireEvent.change(screen.getByRole('textbox', { name: /Cuándo enviar/ }), {
      target: { value: 'Interés por los horarios' },
    })
    const saved = JSON.parse(screen.getByTestId('saved').textContent || '[]')
    expect(saved[0]).toMatchObject({ image_id: image.id, send_when: 'Interés por los horarios' })
    expect(request).toHaveBeenCalledTimes(2)
  })
  it('pide permiso para leer, permite revisar y conserva íntegro el contenido hasta aplicar', async () => {
    request
      .mockResolvedValueOnce(reply({ images: [image] }))
      .mockResolvedValueOnce(reply({ id: image.id, text: 'Lunes a las seis' }))
    blob.mockResolvedValue({ success: false })
    render(<Editor />)
    fireEvent.click(await screen.findByRole('button', { name: 'Leer con IA' }))
    expect(request).toHaveBeenCalledTimes(1)
    expect(screen.getByText(/Se enviará esta imagen a OpenAI/)).toBeVisible()
    fireEvent.click(button('Enviar a OpenAI'))
    const field = await screen.findByLabelText('Texto sugerido')
    expect(field).toHaveValue('Lunes a las seis')
    expect(request).toHaveBeenLastCalledWith(
      libraryPath + '/' + image.id + '/describe',
      expect.objectContaining({ body: JSON.stringify({ confirmed: true, model: 'gpt-6.1-terra', key_revision: 3 }) })
    )
    expect(screen.getByTestId('saved')).not.toHaveTextContent('Lunes')
    fireEvent.change(field, { target: { value: 'Lunes a las siete' } })
    fireEvent.click(button('Aplicar a la ficha'))
    expect(screen.getByRole('textbox', { name: 'Contenido' })).toHaveValue('Clase de verano\n\nLunes a las siete')
  })
  it('separa el vínculo del archivo, conserva el texto y no vuelve a enviar una indicación huérfana', async () => {
    request.mockResolvedValueOnce(reply({ images: [image] }))
    render(<Editor compact={false} profile={{ ...initial, articles: [{ ...pic, send_when: 'Al consultar' }] }} />)
    await screen.findByRole('button', { name: /Ampliar/ })
    fireEvent.click(button('Desvincular'))
    expect(screen.getByRole('textbox', { name: 'Contenido' })).toHaveValue('Clase de verano')
    expect(screen.getByTestId('saved')).not.toHaveTextContent(/image_id|send_when/)
    expect(request).toHaveBeenCalledTimes(1)
  })
  it('mantiene visible una ficha incompleta al desvincular su única imagen en Conocimiento', async () => {
    request.mockResolvedValueOnce(reply({ images: [image] }))
    render(<Editor profile={{ ...initial, articles: [{ ...pic, text: '' }] }} />)
    await screen.findByRole('button', { name: /Ampliar/ })
    fireEvent.click(button('Desvincular'))
    expect(screen.getByText(/Imagen desvinculada/)).toBeVisible()
    expect(button('Adjuntar imagen')).toBeEnabled()
    fireEvent.change(screen.getByRole('textbox', { name: 'Contenido' }), { target: { value: 'Texto vigente' } })
    expect(screen.getByTestId('saved')).toHaveTextContent('Texto vigente')
    expect(screen.getByTestId('saved')).not.toHaveTextContent('image_id')
    expect(screen.getByText('0/8')).toBeVisible()
  })
  it('carga un solo original en la última respuesta y lo libera al cambiar la conversación', async () => {
    const create = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:latest')
    const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
    blob.mockResolvedValueOnce({ success: true, blob: new Blob([new Uint8Array(image.size)], { type: 'image/png' }) })
    const props = { account, user, image, large: true }
    const view = render(<ImageThumb {...props} />)
    expect(blob).not.toHaveBeenCalled()
    view.rerender(<ImageThumb {...props} latest />)
    await waitFor(() => expect(screen.getByRole('img')).toHaveAttribute('src', 'blob:latest'))
    fireEvent.click(button(/Ampliar/))
    expect(screen.getAllByRole('img', { hidden: true }).every((img) => img.getAttribute('src') === 'blob:latest')).toBe(
      true
    )
    fireEvent.click(button('Cerrar'))
    expect(blob).toHaveBeenCalledTimes(1)
    expect(create).toHaveBeenCalledTimes(1)
    expect(revoke).not.toHaveBeenCalled()
    view.rerender(<ImageThumb {...props} />)
    expect(revoke).toHaveBeenCalledWith('blob:latest')
    expect(screen.getByRole('img')).toHaveAttribute('src', 'data:image/jpeg;base64,' + image.thumbnail)
  })
  it('cancela la descarga si cambia la cuenta y no muestra un original tardío', async () => {
    const create = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:stale')
    let finish!: (r: { success: boolean; blob: Blob }) => void
    blob.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        })
    )
    const view = render(<ImageThumb account={account} user={user} image={image} large latest />)
    const signal = blob.mock.calls[0][1]?.signal
    view.rerender(<ImageThumb account="different" user={user} image={image} large />)
    expect(signal?.aborted).toBe(true)
    await act(async () =>
      finish({ success: true, blob: new Blob([new Uint8Array(image.size)], { type: 'image/png' }) })
    )
    expect(create).not.toHaveBeenCalled()
  })
  it('ignora otra cuenta y cancela lecturas al salir', async () => {
    let resolve!: (value: ReturnType<typeof reply>) => void
    request
      .mockImplementationOnce(
        () =>
          new Promise((res) => {
            resolve = res
          })
      )
      .mockResolvedValueOnce(reply({ images: [image] }))
    const view = render(<Editor />)
    const first = request.mock.calls[0][1]?.signal
    view.rerender(<Editor accountID="different" />)
    await act(async () => resolve(reply({ images: [image] })))
    expect(first?.aborted).toBe(true)
    await waitFor(() => expect(screen.getByRole('alert')).toBeVisible())
    expect(screen.queryByText(image.name)).toBeNull()
  })
  it('no permite eliminar sin confirmar ni vincular una misma imagen dos veces', async () => {
    request.mockResolvedValueOnce(
      reply({ images: [image, { ...image, id: '99999999-6666-4567-8758-888888888888', name: 'Otro.png' }] })
    )
    render(<Editor />)
    await screen.findByRole('button', { name: /Ampliar/ })
    fireEvent.click(button('Añadir imagen'))
    fireEvent.click(button(/^Taller_2027.png/))
    expect(button('Usar imagen')).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Quitar de la biblioteca' })).toBeNull()
    fireEvent.click(button(/Otro.png/))
    fireEvent.click(button('Quitar de la biblioteca'))
    expect(screen.getByText(/Los chats conservarán/)).toBeVisible()
    fireEvent.click(button('Cancelar'))
    expect(request).toHaveBeenCalledTimes(1)
  })
  it('mantiene las imágenes y reglas fuera de propuestas de IA y bloquea tipos y tamaños inválidos', () => {
    for (const patch of [{ image_id: undefined }, { send_when: 'siempre' }]) {
      const next = { ...initial, articles: [{ ...pic, ...patch }] }
      expect(profileDiffers(initial, next)).toBe(true)
      expect(sameAgenda(initial, next)).toBe(false)
      expect(validProposal({ message: 'Nueva propuesta', profile: next }, initial)).toBe(false)
    }
    expect(uploadProblem(new File(['a'], 'image.svg', { type: 'image/svg+xml' }))).toContain('JPG')
    expect(
      uploadProblem(new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'photo.jpg', { type: 'image/jpeg' }))
    ).toContain('5 MB')
  })
})
