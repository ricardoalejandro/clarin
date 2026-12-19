import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Chat, Message } from '@/types/chat'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import ChatPanel from './ChatPanel'
import { PHOTO_BATCH_LIMIT } from './chatAttachmentsDraft'

const compress = vi.hoisted(() => vi.fn(async (file: File) => file))
vi.mock('@/utils/imageCompression', () => ({ compressImageStandard: compress }))
vi.mock('@/lib/api', () => ({ subscribeWebSocket: () => () => {} }))
vi.mock('./useChatSendActor', async () => {
  const { getAuthScope, isAuthIdentityChanging } = await import('@/lib/authScope')
  return {
    useChatSendActor: () => ({ actor: { scope: getAuthScope(), userId: 'actor', accountId: 'account' }, revalidate: vi.fn() }),
    sendActorIsCurrent: (actor: { scope: string }) => actor.scope === getAuthScope() && !isAuthIdentityChanging(actor.scope),
  }
})
vi.mock('./MessageBubble', () => ({
  default: ({ message, onRetry }: { message: Message; onRetry: (message: Message) => void }) =>
    <div data-testid="photo" data-state={message.status} data-position={message.album_index}>
      {message.body}
      {message.status === 'failed' && <button onClick={() => onRetry(message)}>Reintentar foto</button>}
    </div>,
}))

const chat = (id: string): Chat => ({ id, jid: id + '@s.whatsapp.net', account_id: 'account', name: 'QA ' + id, device_id: 'device', last_message: '', last_message_at: '', unread_count: 0 })
const panel = (id = 'A') => <ChatPanel chatId={id} initialChat={chat(id)} />
const photo = (i: number) => new File(['test'], 'foto-' + i + '.png', { type: 'image/png' })
const response = (data: object, status = 200) => new Response(JSON.stringify(data), { status })
const composer = () => screen.findByRole('textbox', { name: 'Escribe un mensaje…' })
const preview = () => within(screen.getByRole('dialog', { name: 'Preparar adjuntos' }))
const paste = (element: HTMLElement, files: File[]) => fireEvent.paste(element, { clipboardData: {
  items: files.map(file => ({ kind: 'file', getAsFile: () => file })), files,
} })

function setup(failedIndex?: number, group?: Chat) {
  const uploads: string[] = []
  const bodies: Record<string, string | number>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
    if (url === '/api/media/upload') {
      const name = ((init.body as FormData).get('file') as File).name
      uploads.push(name)
      return response({ success: true, proxy_url: '/api/media/file/account/' + name })
    }
    if (url === '/api/messages/send') {
      const body = JSON.parse(String(init.body))
      bodies.push(body)
      if (failedIndex !== undefined && body.album_index === failedIndex) {
        failedIndex = undefined
        return response({ success: false, error: 'Operación rechazada' }, 400)
      }
      return response({ success: true, message: {
        ...body, id: 'row-' + bodies.length, message_id: 'wa-' + bodies.length, account_id: 'account',
        message_type: 'image', status: 'sent', is_from_me: true, timestamp: new Date().toISOString(),
      } })
    }
    if (url.includes('/group/participants?')) return response({
      success: true, participants: [{ jid: '12345@s.whatsapp.net', name: 'María León', role: 'member', is_self: false }],
    })
    if (/^\/api\/chats\/[AB]$/.test(url)) return response({
      success: true, chat: group ?? chat(url.slice(-1)),
      device: { id: 'device', provider: 'whatsapp_web', status: 'connected', name: 'QA', runtime_capabilities: { can_start_chat: true, can_send_group_messages: true, can_list_groups: true } },
    })
    return response({ success: true, messages: [], stickers: [], quick_replies: [] })
  }))
  return { uploads, bodies }
}

describe('photo composer', () => {
  beforeEach(() => {
    completeAuthIdentityChange()
    localStorage.setItem('token', 'test')
    compress.mockReset().mockImplementation(async file => file)
    const NativeURL = URL
    let next = 0
    vi.stubGlobal('URL', class extends NativeURL {
      static createObjectURL = vi.fn(() => 'blob:test-' + ++next)
      static revokeObjectURL = vi.fn()
    })
  })
  afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks(); completeAuthIdentityChange() })

  it('prepares ten pasted images before submit, appends via caption paste and drop, then sends the chosen order once', async () => {
    const { uploads, bodies } = setup(1)
    const view = render(panel())
    const initial = await composer()
    const picker = view.container.querySelector<HTMLInputElement>('input[accept="image/*,video/*,audio/*"]')!
    expect(picker.multiple).toBe(true)
    paste(initial, Array.from({ length: 10 }, (_, i) => photo(i)))
    await waitFor(() => expect(compress).toHaveBeenCalledTimes(10))
    expect(uploads).toHaveLength(0)
    const caption = preview().getByRole('textbox')
    fireEvent.paste(caption, { clipboardData: { getData: () => 'Primera' } })
    paste(caption, [photo(10)])
    expect(preview().getByRole('button', { name: 'Enviar 11 fotos' })).toBeEnabled()
    fireEvent.drop(preview().getByRole('textbox'), { dataTransfer: { files: [photo(11)], types: ['Files'] } })
    fireEvent.click(preview().getByRole('button', { name: 'Quitar foto seleccionada' }))
    fireEvent.click(preview().getByRole('button', { name: 'Foto 2 de 11' }))
    fireEvent.click(preview().getByRole('button', { name: 'Mover foto a la izquierda' }))
    fireEvent.paste(preview().getByRole('textbox'), { clipboardData: { getData: () => 'Segunda' } })
    fireEvent.click(preview().getByRole('button', { name: 'Enviar 11 fotos' }))
    expect(screen.getAllByTestId('photo')).toHaveLength(11)
    fireEvent.click(await screen.findByRole('button', { name: 'Reintentar foto' }))
    await waitFor(() => expect(bodies).toHaveLength(12))
    expect(uploads).toEqual([1, 0, 2, 3, 4, 5, 6, 7, 8, 9, 10].map(i => photo(i).name))
    expect(bodies[0].body).toBe('Segunda')
    expect(bodies[1].body).toBe('Primera')
    expect(bodies[2]).toEqual(bodies[1])
    expect(new Set(bodies.map(body => body.client_operation_id)).size).toBe(11)
    expect(new Set(bodies.map(body => body.album_id))).toEqual(new Set([bodies[0].album_id]))
    expect(bodies[0].album_id).toMatch(/^local:/)
    expect(bodies.map(body => body.album_index)).toEqual([0, 1, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10])
    expect(bodies.every(body => body.chat_id === 'A' && body.to === chat('A').jid)).toBe(true)
    expect(await screen.findByRole('group', { name: 'Álbum de 11 fotos' })).toBeVisible()
    expect(screen.queryByTestId('photo')).toBeNull()
  })

  it.each(['move', 'remove'])('restores the original text and group mention on cancel after a %s, independent of captions', async action => {
    const group: Chat = { ...chat('A'), jid: '120000@g.us', kind: 'group',
      group: { subject: 'QA', participant_count: 2, membership_status: 'member', announce: false, can_send: true } }
    const { uploads, bodies } = setup(undefined, group)
    render(<ChatPanel chatId={group.id} initialChat={group} />)
    const input = await composer()
    fireEvent.paste(input, { clipboardData: { getData: () => 'Hola @Mar' } })
    fireEvent.click(await screen.findByRole('option', { name: 'María León' }))
    paste(input, [photo(1), photo(2)])
    fireEvent.click(preview().getByRole('button', { name: 'Foto 2 de 2' }))
    fireEvent.paste(preview().getByRole('textbox'), { clipboardData: { getData: () => 'Otra leyenda' } })
    fireEvent.click(preview().getByRole('button', { name: 'Foto 1 de 2, con pie de foto' }))
    fireEvent.click(preview().getByRole('button', { name: 'Mover foto a la derecha' }))
    if (action === 'remove') {
      fireEvent.click(preview().getByRole('button', { name: 'Quitar foto seleccionada' }))
      paste(preview().getByRole('textbox'), [photo(3)])
    }
    fireEvent.click(preview().getByRole('button', { name: 'Cancelar adjunto' }))
    expect(await composer()).toHaveTextContent('Hola @María León')
    expect(screen.getByLabelText('Personas mencionadas')).toHaveTextContent('María León')
    expect(uploads).toHaveLength(0)
    expect(bodies).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Enviar mensaje' }))
    await waitFor(() => expect(bodies[0]).toMatchObject({ body: 'Hola @12345', mentions: [{ jid: '12345@s.whatsapp.net', name: 'María León' }] }))
  })

  it('keeps the prior selection intact on overflow and mixed types and releases removed previews', async () => {
    const { uploads } = setup()
    render(panel())
    paste(await composer(), [photo(0), photo(1)])
    paste(preview().getByRole('textbox'), Array.from({ length: PHOTO_BATCH_LIMIT }, (_, i) => photo(i)))
    expect(preview().getByRole('alert')).toHaveTextContent('hasta ' + PHOTO_BATCH_LIMIT)
    const large = Array.from({ length: 17 }, (_, i) => Object.defineProperty(photo(i), 'size', { value: 32 * 1024 * 1024 }))
    paste(preview().getByRole('textbox'), large)
    expect(preview().getByRole('alert')).toHaveTextContent('512 MB')
    paste(preview().getByRole('textbox'), [photo(2), new File(['gif'], 'animation.gif', { type: 'image/gif' })])
    expect(preview().getByRole('alert')).toHaveTextContent('Solo puedes combinar fotos')
    expect(preview().getByRole('button', { name: 'Enviar 2 fotos' })).toBeEnabled()
    fireEvent.click(preview().getByRole('button', { name: 'Cancelar adjunto' }))
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:test-1')
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:test-2')
    expect(uploads).toHaveLength(0)
  })

  it('stages 50 clipboard files with one decode at a time and never feeds originals to the strip', async () => {
    const { uploads } = setup()
    let finish!: (file: File) => void
    compress.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    render(panel())
    paste(await composer(), Array.from({ length: 50 }, (_, i) => photo(i)))
    await waitFor(() => expect(compress).toHaveBeenCalledOnce())
    expect(preview().getByRole('button', { name: 'Enviar 50 fotos' })).toBeEnabled()
    expect(preview().getByRole('group', { name: 'Fotos para enviar' }).querySelectorAll('img')).toHaveLength(0)
    fireEvent.click(preview().getByRole('button', { name: 'Cancelar adjunto' }))
    await act(async () => finish(photo(0)))
    expect(compress).toHaveBeenCalledOnce()
    expect(URL.revokeObjectURL).toHaveBeenCalledTimes(50)
    expect(uploads).toHaveLength(0)
  })

  it('sends 50 mixed clipboard representations in order, retaining duplicates and normalizing empty photo MIME types', async () => {
    const { uploads, bodies } = setup()
    render(panel())
    const files = Array.from({ length: 50 }, (_, i) => photo(i))
    files[1] = files[0]
    files[2] = new File(['contents'], 'picture.JPG')
    fireEvent.paste(await composer(), { clipboardData: {
      files, items: [{ kind: 'file', getAsFile: () => files[0] }],
    } })
    fireEvent.click(preview().getByRole('button', { name: 'Enviar 50 fotos' }))
    await waitFor(() => expect(bodies).toHaveLength(50), { timeout: 4000 })
    expect(uploads).toEqual(files.map(file => file.name))
    expect(new Set(bodies.map(body => body.client_operation_id)).size).toBe(50)
    expect(bodies.map(body => body.album_index)).toEqual(files.map((_, index) => index))
    expect(compress.mock.calls.find(([file]) => file.name === 'picture.JPG')?.[0].type).toBe('image/jpeg')
    expect(await screen.findByRole('group', { name: 'Álbum de 50 fotos' })).toBeVisible()
  }, 8000)

  it('keeps an admitted batch on the original recipient when switching to another conversation', async () => {
    const { uploads, bodies } = setup(0)
    const view = render(panel())
    paste(await composer(), [photo(0), photo(1), photo(2)])
    fireEvent.click(preview().getByRole('button', { name: 'Enviar 3 fotos' }))
    const retry = await screen.findByRole('button', { name: 'Reintentar foto' })
    expect(uploads).toHaveLength(1)
    fireEvent.click(retry)
    view.rerender(panel('B'))
    await waitFor(() => expect(bodies).toHaveLength(4))
    expect(uploads).toHaveLength(3)
    expect(bodies.every(body => body.chat_id === 'A' && body.to === chat('A').jid)).toBe(true)
    expect(screen.queryByTestId('photo')).toBeNull()
  })

  it.each(['switch', 'session'])('shows queued photos before local preparation and cancels a stale %s submission', async change => {
    const { uploads, bodies } = setup()
    let finish!: (file: File) => void
    compress.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const view = render(panel())
    await composer()
    fireEvent.change(view.container.querySelector('input[multiple]')!, { target: { files: [photo(0), photo(1)] } })
    await waitFor(() => expect(compress).toHaveBeenCalledTimes(1))
    fireEvent.click(preview().getByRole('button', { name: 'Enviar 2 fotos' }))
    expect(screen.getAllByTestId('photo')).toHaveLength(2)
    if (change === 'switch') {
      view.rerender(panel('B'))
      await composer()
      expect(screen.queryByTestId('photo')).toBeNull()
      view.rerender(panel('A'))
      await screen.findByRole('button', { name: 'Enviar 2 fotos' })
    } else act(() => beginAuthIdentityChange())
    await act(async () => finish(photo(0)))
    expect(uploads).toHaveLength(0)
    expect(bodies).toHaveLength(0)
  })
})
