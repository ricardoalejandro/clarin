import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { createRef, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ContactDetailSurfaceHandle } from '@/components/contact-details/ContactDetailSurface'
import ContactPanel, { type ContactPanelHandle } from './ContactPanel'

const mocks = vi.hoisted(() => ({ canClose: vi.fn() }))
vi.mock('@/components/LeadDetailPanel', () => ({ default: ({ hideTasks, hideStageSelector }: { hideTasks: boolean; hideStageSelector: boolean }) => <div>
  <span>Notas de la oportunidad</span>
  {!hideTasks && <span>Tareas de la oportunidad duplicadas</span>}
  {!hideStageSelector && <span>Etapa duplicada</span>}
</div> }))
vi.mock('@/components/task-work/RelatedTasksPanel', () => ({ default: ({ scope }: { scope: { contactId: string; leadId?: string } }) =>
  <span>Tareas {scope.contactId}/{scope.leadId || 'contacto'}</span> }))
vi.mock('@/components/contact-details/ContactDetailSurface', async () => {
  const { forwardRef, useImperativeHandle, useState } = await import('react')
  return {
  default: forwardRef<ContactDetailSurfaceHandle, { onClose: () => void; onSendMessage?: () => void; contextContent?: ReactNode; lineInfo?: ReactNode; relatedTasks?: ReactNode }>(function Detail({ onClose, onSendMessage, contextContent, lineInfo, relatedTasks }, ref) {
    const [draft, setDraft] = useState('')
    useImperativeHandle(ref, () => ({ canClose: mocks.canClose, requestClose: () => { if (!mocks.canClose()) return false; onClose(); return true } }))
    return <><input aria-label="Borrador de nota" value={draft} onChange={event => setDraft(event.target.value)} /><button onClick={onSendMessage} disabled={!onSendMessage}>Mensaje</button>{lineInfo}{contextContent}{relatedTasks}</>
  }),
  }
})

beforeEach(() => {
  mocks.canClose.mockReset().mockReturnValue(true)
  vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ success: true, contact: { id: 'contact-1', name: 'Contacto de prueba', phone: '51999999999', is_group: false }, opportunities: [] }) } as Response)))
})
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

describe('ContactPanel conversation continuity', () => {
  it('guards Message and exposes a synchronous non-closing draft guard to its owner', async () => {
    const ref = createRef<ContactPanelHandle>()
    const onClose = vi.fn()
    const onFocus = vi.fn()
    render(<ContactPanel ref={ref} chatId="chat-1" isOpen onClose={onClose} onFocusConversation={onFocus} />)
    const message = await screen.findByRole('button', { name: 'Mensaje' })
    mocks.canClose.mockReturnValue(false)
    expect(ref.current?.canClose()).toBe(false)
    fireEvent.click(message)
    expect(onFocus).not.toHaveBeenCalled()
    expect(onClose).not.toHaveBeenCalled()
    mocks.canClose.mockReturnValue(true)
    expect(ref.current?.canClose()).toBe(true)
    fireEvent.click(message)
    expect(onFocus).toHaveBeenCalledTimes(1)
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Cerrar detalles' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('keeps a note draft mounted while refreshing contextual contact actions', async () => {
    const body = { success: true, contact: { id: 'contact-1', name: 'Contacto', phone: '51999999999', is_group: false, do_not_contact: true }, opportunities: [] }
    let reads = 0
    let finishRefresh!: (response: Response) => void
    vi.mocked(fetch).mockImplementation(async (_input, options) => {
      if (!options?.method) {
        reads++
        if (reads === 2) return new Promise(resolve => { finishRefresh = resolve })
      }
      return { ok: true, json: async () => body } as Response
    })
    render(<ContactPanel chatId="chat-1" isOpen onClose={vi.fn()} />)
    const draft = await screen.findByRole('textbox', { name: 'Borrador de nota' })
    fireEvent.change(draft, { target: { value: 'Continúa aquí' } })
    fireEvent.click(screen.getByRole('button', { name: 'Permitir contacto' }))
    await waitFor(() => expect(reads).toBe(2))
    expect(screen.getByRole('textbox', { name: 'Borrador de nota' })).toBe(draft)
    expect(draft).toHaveValue('Continúa aquí')
    await act(async () => { finishRefresh({ ok: true, json: async () => body } as Response) })
    expect(draft).toHaveValue('Continúa aquí')
  })

  it('focuses the conversation without asking to discard a note when wide Details stays open', async () => {
    const onFocus = vi.fn()
    mocks.canClose.mockReturnValue(false)
    render(<ContactPanel chatId="chat-1" isOpen onClose={vi.fn()} onFocusConversation={onFocus} focusConversationClosesDetails={false} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Mensaje' }))
    expect(onFocus).toHaveBeenCalledTimes(1)
    expect(mocks.canClose).not.toHaveBeenCalled()
  })

  it('retains the same note and scroll owner across maximize, restore and return to the conversation', async () => {
    const onFocus = vi.fn()
    const { container } = render(<ContactPanel chatId="chat-1" isOpen onClose={vi.fn()} onFocusConversation={onFocus} focusConversationClosesDetails={false} />)
    const draft = await screen.findByLabelText('Borrador de nota')
    expect(screen.getByText('Tareas contact-1/contacto')).toBeVisible()
    const scroll = container.querySelector<HTMLElement>('[data-chat-contact-scroll]')!
    fireEvent.change(draft, { target: { value: 'Pendiente' } })
    scroll.scrollTop = 315
    fireEvent.click(screen.getByRole('button', { name: 'Ampliar ficha' }))
    expect(screen.getByRole('dialog', { name: 'Ficha del contacto' })).toHaveAttribute('aria-modal', 'true')
    scroll.scrollTop = 60
    fireEvent.click(screen.getByRole('button', { name: 'Restaurar ficha' }))
    expect(container.querySelector('[data-chat-contact-scroll]')).toBe(scroll)
    expect(scroll.scrollTop).toBe(315)
    expect(screen.getByLabelText('Borrador de nota')).toBe(draft)
    expect(draft).toHaveValue('Pendiente')
    fireEvent.click(screen.getByRole('button', { name: 'Ampliar ficha' }))
    fireEvent.click(screen.getByRole('button', { name: 'Mensaje' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(onFocus).toHaveBeenCalledOnce()
    expect(mocks.canClose).not.toHaveBeenCalled()
  })
})

const contact = { id: 'contact-1', name: 'Prueba', is_group: false }
const lead = { id: 'lead-1', title: 'Inscripción', contact_id: contact.id, status: 'open', pipeline_id: 'p1', pipeline_name: 'Cursos', stage_id: 'one', stage_name: 'Nuevo' }
const pipelines = [
  { id: 'p1', name: 'Cursos', stages: [
    { id: 'one', name: 'Nuevo', position: 0, stage_type: 'active' },
    { id: 'two', name: 'Interés', position: 1, stage_type: 'active' },
    { id: 'end', name: 'Perdida', position: 2, stage_type: 'lost' },
  ] },
  { id: 'p2', name: 'Webinars', stages: [{ id: 'another', name: 'Asistencia', position: 0, stage_type: 'active' }] },
]
const device = { id: '1', name: 'Ventas', phone: '51999999999', status: 'connected', provider: 'whatsapp_web' }
const response = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status })
const catalog = () => response({ success: true, pipelines })
const details = () => response({ success: true, contact, device, opportunities: [lead], lead })

describe('commercial controls in chat contact details', () => {
  it('shows the actual line, one task scope and a stage picker for the current pipeline, keeping a failed move visible', async () => {
    const requests: unknown[] = []
    vi.mocked(fetch).mockImplementation(async (url, options) => {
      if (url === '/api/pipelines') return catalog()
      if (url === '/api/leads/lead-1/stage') {
        requests.push(JSON.parse(String(options?.body)))
        if (requests.length === 1) return response({ success: false, error: 'Etapa ya eliminada' }, 409)
        return response({ success: true, lead: { ...lead, stage_id: null, stage_name: null } })
      }
      return details()
    })
    render(<ContactPanel chatId="chat-1" isOpen onClose={vi.fn()} deviceName="Otra línea" />)
    const picker = await screen.findByRole('combobox', { name: 'Etapa actual: Nuevo' })
    await waitFor(() => expect(picker).toBeEnabled())
    const line = screen.getByRole('group', { name: 'Línea de WhatsApp' })
    expect(line).toHaveTextContent('Ventas')
    expect(line).toHaveTextContent('+51999999999 · WhatsApp Web')
    expect(line).toHaveTextContent('Conectado')
    expect(screen.getByText('Tareas contact-1/lead-1')).toBeVisible()
    expect(screen.queryByText(/duplicad/)).not.toBeInTheDocument()
    expect(screen.getByText('Notas de la oportunidad')).not.toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Más detalles' }))
    expect(screen.getByText('Notas de la oportunidad')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Ampliar ficha' }))
    fireEvent.click(picker)
    expect(screen.queryByRole('option', { name: 'Asistencia' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('option', { name: 'Interés' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Etapa ya eliminada')
    expect(picker).toHaveAccessibleName('Etapa actual: Nuevo')
    fireEvent.click(picker)
    fireEvent.click(screen.getByRole('option', { name: 'Sin etapa' }))
    expect(await screen.findByRole('combobox', { name: 'Etapa actual: Sin etapa' })).toBeVisible()
    expect(requests).toEqual([{ stage_id: 'two' }, { stage_id: null }])
  })

  it('requires an explicit reason to lose a lead and preserves the choice on rejection', async () => {
    const update = vi.fn(() => response({ success: false, error: 'No tienes permiso para cerrar' }, 403))
    vi.mocked(fetch).mockImplementation(async (url, options) => options?.method === 'PATCH' ? update() : url === '/api/pipelines' ? catalog() : details())
    render(<ContactPanel chatId="chat-1" isOpen onClose={vi.fn()} />)
    const picker = await screen.findByRole('combobox', { name: 'Etapa actual: Nuevo' })
    await waitFor(() => expect(picker).toBeEnabled())
    fireEvent.click(picker)
    fireEvent.click(screen.getByRole('option', { name: 'Perdida' }))
    const confirm = screen.getByRole('button', { name: 'Confirmar perdida' })
    expect(confirm).toBeDisabled()
    expect(update).not.toHaveBeenCalled()
    const reason = screen.getByLabelText(/Motivo de pérdida/)
    fireEvent.change(reason, { target: { value: 'Solicitó el cierre' } })
    fireEvent.click(confirm)
    expect(await screen.findByRole('alert')).toHaveTextContent('No tienes permiso para cerrar')
    expect(reason).toHaveValue('Solicitó el cierre')
    expect(picker).toHaveAccessibleName('Etapa actual: Nuevo')
    expect(fetch).toHaveBeenCalledWith('/api/leads/lead-1/stage', expect.objectContaining({ body: JSON.stringify({ stage_id: 'end', close_reason: 'Solicitó el cierre' }) }))
  })

  it('keeps the configured incoming destination, reloads a failed catalog and permits only active stages from the chosen pipeline', async () => {
    const requests: unknown[] = []
    let attempts = 0
    vi.mocked(fetch).mockImplementation(async (url, options) => {
      if (url === '/api/pipelines') return ++attempts === 1 ? response({ error: 'Catálogo no disponible' }, 500) : catalog()
      if (url === '/api/leads') {
        requests.push(JSON.parse(String(options?.body)))
        if (requests.length === 1) return response({ error: 'Valida el concepto' }, 422)
        if (requests.length === 2) return response({ error: 'Ya existe una oportunidad', code: 'possible_duplicate' }, 409)
        return response({ success: true, lead }, 201)
      }
      return requests.length >= 3 ? details() : response({ success: true, contact, opportunities: [] })
    })
    render(<ContactPanel chatId="chat-1" isOpen onClose={vi.fn()} />)
    const create = () => screen.getByRole('button', { name: 'Crear' })
    fireEvent.click(await screen.findByRole('button', { name: 'Crear' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Catálogo no disponible')
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    await screen.findByRole('option', { name: 'Cursos' })
    fireEvent.click(create())
    expect(await screen.findByRole('alert')).toHaveTextContent('Valida el concepto')
    expect(requests[0]).toEqual({ title: 'Consulta por WhatsApp', source: 'whatsapp', contact_id: 'contact-1' })
    fireEvent.change(screen.getByLabelText('Concepto de la oportunidad'), { target: { value: 'Inscripción' } })
    const pipeline = screen.getByRole('combobox', { name: 'Pipeline' })
    const stage = screen.getByRole('combobox', { name: 'Etapa inicial' })
    fireEvent.change(pipeline, { target: { value: 'p2' } })
    fireEvent.change(stage, { target: { value: 'another' } })
    fireEvent.change(pipeline, { target: { value: 'p1' } })
    expect(stage).toHaveValue('')
    expect(create()).toBeDisabled()
    expect(screen.queryByRole('option', { name: 'Perdida' })).not.toBeInTheDocument()
    expect(screen.queryByRole('option', { name: 'Asistencia' })).not.toBeInTheDocument()
    fireEvent.change(stage, { target: { value: 'one' } })
    fireEvent.click(create())
    expect(await screen.findByRole('alert')).toHaveTextContent('Ya existe una oportunidad')
    expect(stage).toHaveValue('one')
    fireEvent.click(screen.getByRole('button', { name: 'Crear de todas formas' }))
    expect(await screen.findByText('Tareas contact-1/lead-1')).toBeVisible()
    const payload = { contact_id: 'contact-1', title: 'Inscripción', source: 'whatsapp', stage_id: 'one' }
    expect(requests.slice(1)).toEqual([payload, { ...payload, confirm_duplicate: true }])
  })
})
