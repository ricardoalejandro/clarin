import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import CloudAttachment from '@/app/dashboard/chat-api/CloudAttachment'
import {
  checkCloudAttachment, cloudAttachmentForm, cloudAttachmentKey, cloudOutcomeUncertain,
  createCloudAttachments, type CloudFile,
} from '@/lib/cloudAttachments'

const chat = { id: 'first', device_id: 'line', name: 'Contacto', jid: 'private@bsuid', last_message: '', last_message_at: '', unread_count: 0 }
const key = cloudAttachmentKey(chat)
const read = (s: string) => Array.from(s, char => char.charCodeAt(0))
const word = (n: number) => [(n >> 24) & 255, (n >> 16) & 255, (n >> 8) & 255, n & 255]
const box = (name: string, contents: number[]) => [...word(contents.length + 8), ...read(name), ...contents]
const track = (type: string, codec: string) => box('trak', box('mdia', [
  ...box('hdlr', [...word(0), ...word(0), ...read(type)]),
  ...box('minf', box('stbl', box('stsd', [...word(0), ...word(1), ...box(codec, [])]))),
]))
const mp4 = (...tracks: number[][]) => [...box('ftyp', read('isom')), ...box('moov', tracks.flat())]
const png = (w = 320, h = 240) => [137, 80, 78, 71, 13, 10, 26, 10, ...word(13), ...read('IHDR'), ...word(w), ...word(h), ...read('IEND'), ...word(0xae426082)]

// jsdom does not expose File.arrayBuffer. The metadata readers use only
// headers here. Real decoded images are covered by the browser fixture.
function file(name: string, bytes: number[], type = '') {
  const data = new Uint8Array(bytes)
  const source = new File([data], name, { type })
  Object.defineProperties(source, {
    arrayBuffer: { value: async () => data.slice().buffer },
    slice: { value: (start: number, end?: number) => ({ arrayBuffer: async () => data.slice(start, end).buffer }) },
  })
  return source
}

describe('Adjuntos de la línea oficial', () => {
  it('exige nombre de archivo válido, formato, contenido y límites antes de preparar el envío', async () => {
    for (const name of ['informe.gif', 'prueba.txt', 'foto.png.exe', 'a/b.png', 'a\\b.png', 'a"b.png',
      'oculto\u200e.png', 'a\n.png', 'p'.repeat(147) + '.png', '.png', '... .png', 'á'.repeat(126) + '.png']) {
      expect(await checkCloudAttachment(file(name, png()))).toHaveProperty('error')
    }
    for (const bad of [file('vacio.pdf', []), file('foto.png', png(), 'image/jpeg'), file('foto.jpg', png()),
      file('foto.png', png(8193, 1)), file('grande.png', png(4097, 4096)), file('incompleto.pdf', read('%PDF-1.7')),
      file('audio.mp3', read('RIFF'))]) {
      expect(await checkCloudAttachment(bad)).toHaveProperty('error')
    }
    for (const [name, limit] of [['a.pdf', 32], ['a.png', 5], ['a.jpg', 5], ['a.mp4', 16], ['a.mp3', 16]] as const) {
      const large = file(name, [1])
      Object.defineProperty(large, 'size', { value: limit * 1024 * 1024 + 1 })
      expect(await checkCloudAttachment(large)).toMatchObject({ error: expect.stringContaining(limit + ' MiB') })
    }
    expect(await checkCloudAttachment(file('foto.PNG', png(4096, 4096)))).toMatchObject({ kind: 'image' })
    expect(await checkCloudAttachment(file('foto.jpeg', [255, 216, 255, 192, 0, 7, 8, 0, 4, 0, 4, 255, 217]))).toMatchObject({ kind: 'image' })
    expect(await checkCloudAttachment(file('ficha.pdf', read('%PDF-1.7\n%%EOF\n')))).toMatchObject({ kind: 'document' })
    expect(await checkCloudAttachment(file('voz.mp3', [255, 251, 144, 0, 0]))).toMatchObject({ kind: 'audio' })
  })

  it('lee las pistas MP4 y evita confundir cadenas del contenido con códecs', async () => {
    const video = track('vide', 'avc1')
    const audio = track('soun', 'mp4a')
    for (const bytes of [mp4(video), mp4(video, audio), mp4(audio, track('vide', 'avc3'))]) {
      expect(await checkCloudAttachment(file('video.mp4', bytes))).toMatchObject({ kind: 'video' })
    }
    for (const bytes of [mp4(audio), mp4(video, audio, audio), mp4(video, video), mp4(track('vide', 'hvc1')),
      mp4(video, track('soun', 'opus')), [...mp4(), ...box('mdat', read('avc1mp4a'))]]) {
      expect(await checkCloudAttachment(file('video.mp4', bytes))).toMatchObject({ error: expect.stringContaining('H.264') })
    }
  })

  it('conserva la operación, el archivo exacto y la leyenda en un envío incierto, aislados por línea y sesión', () => {
    const store = createCloudAttachments()
    const image: CloudFile = { kind: 'image', file: file('prueba.png', png()) }
    expect(store.stage(key, image)).toBe(true)
    expect(store.stage(key, { ...image, file: file('otro.png', png()) })).toBe(false)
    expect(store.get(cloudAttachmentKey({ ...chat, device_id: 'other' }))).toBeUndefined()
    expect(createCloudAttachments().get(key)).toBeUndefined()
    store.edit(key, store.get(key)!, '😀'.repeat(1025))
    expect(store.begin(key, store.get(key)!)).toBeUndefined()
    store.edit(key, store.get(key)!, 'a\u0000b')
    expect(store.begin(key, store.get(key)!)).toBeUndefined()
    const text = '😀'.repeat(1024)
    store.edit(key, store.get(key)!, text)
    const original = store.get(key)!
    const first = store.begin(key, original)!
    expect(first.operationID).toMatch(/^[0-9a-f-]{36}$/)
    expect(store.begin(key, original)).toBeUndefined()
    store.remove(key, store.get(key)!)
    first.finish('Pendiente', true)
    const retained = store.get(key)!
    store.edit(key, retained, 'No debe reemplazarse')
    expect(store.get(key)).toMatchObject({ body: text, phase: 'unknown' })
    const second = store.begin(key, retained)!
    expect(second.operationID).toEqual(first.operationID)
    first.finish()
    expect(store.get(key)?.file).toBe(image.file)
    second.finish()
    expect(store.get(key)).toBeUndefined()
  })

  it('distingue rechazo, comprobación, subida y audio sin leyenda', () => {
    expect([undefined, 408, 500, 502, 503].every(status => cloudOutcomeUncertain(status))).toBe(true)
    for (const code of ['send_outcome_pending', 'meta_send_state_unknown', 'send_operation_conflict']) {
      expect(cloudOutcomeUncertain(409, code)).toBe(true)
    }
    for (const code of ['cloud_attachment_invalid', 'cloud_attachment_upload_failed', 'meta_send_rejected']) {
      expect(cloudOutcomeUncertain(422, code)).toBe(false)
    }
    const audio = file('voz.mp3', [255, 251, 144, 0, 0], 'audio/mpeg')
    const store = createCloudAttachments()
    store.stage(key, { kind: 'audio', file: audio })
    store.edit(key, store.get(key)!, 'No se admite')
    expect(store.get(key)?.body).toBe('')
    const first = store.begin(key, store.get(key)!)!
    first.finish('Rechazado')
    const second = store.begin(key, store.get(key)!)!
    expect(second.operationID).not.toEqual(first.operationID)
    const form = cloudAttachmentForm({ type: 'attachment', body: '', file: audio, chat_id: 'first', client_operation_id: second.operationID }, 'line')
    expect(Array.from(form.keys())).toEqual(['chat_id', 'device_id', 'client_operation_id', 'file'])
    expect(form.get('file')).toBe(audio)
  })
})

beforeAll(() => {
  Object.assign(HTMLDialogElement.prototype, {
    showModal(this: HTMLDialogElement) { this.open = true },
    close(this: HTMLDialogElement) { this.open = false },
  })
})
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('presenta un solo archivo local, exige confirmación, devuelve el foco y libera su URL efímera', async () => {
  const revoke = vi.fn()
  vi.stubGlobal('URL', { createObjectURL: () => 'blob:local', revokeObjectURL: revoke })
  vi.stubGlobal('matchMedia', () => ({ matches: true }))
  const store = createCloudAttachments()
  const send = vi.fn()
  render(<section data-cloud-thread><CloudAttachment chat={chat} name="Contacto" line="Pruebas" disabled={false} files={store} onSend={send} /></section>)
  const picker = screen.getByLabelText('Elegir archivo')
  const image = file('diseño.png', png(), 'image/png')
  fireEvent.change(picker, { target: { files: [image] } })
  const caption = await screen.findByLabelText('Texto del adjunto')
  expect(caption).toHaveFocus()
  expect(await screen.findByAltText('Vista previa del adjunto')).toHaveAttribute('src', 'blob:local')
  fireEvent.change(caption, { target: { value: 'Prueba' } })
  fireEvent.keyDown(caption, { key: 'Enter' })
  expect(send).not.toHaveBeenCalled()
  fireEvent.keyDown(caption, { key: 'Enter', ctrlKey: true })
  expect(send).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ file: image, body: 'Prueba' }))
  fireEvent.click(screen.getByLabelText('Volver al chat'))
  expect(screen.getByLabelText('Revisar adjunto')).toHaveFocus()
  await waitFor(() => expect(revoke).toHaveBeenCalledWith('blob:local'))
  fireEvent.click(screen.getByLabelText('Revisar adjunto'))
  act(() => { store.begin(key, store.get(key)!)!.finish('Sin confirmar', true) })
  expect(screen.getByLabelText('Texto del adjunto')).toHaveAttribute('readonly')
  fireEvent.click(screen.getByLabelText('Quitar archivo'))
  expect(screen.getByRole('alert')).toHaveTextContent('El archivo pudo llegar')
  fireEvent.click(screen.getByLabelText('Descartar adjunto'))
  expect(store.get(key)).toBeUndefined()
  expect(screen.getByLabelText('Adjuntar archivo')).toHaveFocus()
})
