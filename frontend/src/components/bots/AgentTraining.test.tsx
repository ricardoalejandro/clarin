import { useState } from 'react'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { AgentAgenda, articleStatus } from './AgentAgenda'
import { CharacterPicker } from './AgentIdentity'
import { ExamplesPanel, HandoffPanel } from './AgentTraining'
import { ChatMemory, MemorySettings } from './AgentMemory'
import { defaultContext } from './conversationContext'
import { blankProfile, editorFor, profileDiffers, proposalSection, type Profile } from './botStudio'
import { designInputIssue, draftChanges, selectedProfile, validProposal } from './designProposal'

vi.mock('@/lib/api', () => ({ api: vi.fn() }))
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.resetAllMocks()
})
const request = vi.mocked(api)
const start = { ...blankProfile, name: 'Luna' }
function Form() {
  const [profile, set] = useState<Profile>(start)
  const onChange = (p: Partial<Profile>) => set({ ...profile, ...p })
  return (
    <>
      <ExamplesPanel profile={profile} onChange={onChange} onTry={() => {}} />
      <CharacterPicker profile={profile} change={onChange} />
      <HandoffPanel profile={profile} onChange={onChange} />
    </>
  )
}
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))

describe('Agentes IA', () => {
  it('propone pedir confirmación desde la creación de un agente', () => {
    expect(editorFor().profile.handoff_mode).toBe('confirm')
  })
  it('abre solo el apartado modificado aunque el servidor complete campos opcionales', () => {
    const original = editorFor().profile
    const next = { ...original, handoff_notice: '', handoff_prompt: '', knowledge: 'De lunes a viernes' }
    expect(proposalSection(next, original)).toBe('knowledge')
    expect(proposalSection({ ...next, handoff_notice: 'Unos minutos' }, original)).toBe('handoff')
    const dialogue = { id: '1', question: 'Hola', answer: '¡Buenas!' }
    expect(proposalSection({ ...next, dialogues: [dialogue] }, original)).toBe('examples')
    expect(
      proposalSection(
        { ...next, dialogues: [dialogue] },
        { ...original, dialogues: [{ ...dialogue, disabled: false }] }
      )
    ).toBe('knowledge')
  })
  it('acepta el último emoji sin truncar el campo y bloquea el guardado al superar el límite', () => {
    render(<Form />)
    click('Añadir ejemplo')
    const answer = screen.getByLabelText('Agente')
    const text = 'e'.repeat(1195) + '😊'.repeat(5)
    const profile = { ...start, dialogues: [{ id: '1', question: 'Hola', answer: text }] }
    fireEvent.change(answer, { target: { value: text } })
    expect(answer).not.toHaveAttribute('maxlength')
    expect(answer).toHaveAttribute('aria-invalid', 'false')
    expect(designInputIssue(profile)).toBeUndefined()
    fireEvent.change(answer, { target: { value: text + '😊' } })
    expect(answer).toHaveAttribute('aria-invalid', 'true')
    expect(designInputIssue({ ...profile, dialogues: [{ ...profile.dialogues[0], answer: text + '😊' }] }))
      .toMatchObject({ section: 'examples' })
  })
  it('añade, pausa, edita y elimina ejemplos sin alterar el resto del borrador', () => {
    render(<Form />)
    click('Panda')
    click('Añadir ejemplo')
    fireEvent.change(screen.getByLabelText('Cliente'), { target: { value: 'Buenas tardes' } })
    fireEvent.change(screen.getByLabelText('Agente'), { target: { value: 'Hola' } })
    click('Pausar ejemplo 1')
    click('Añadir ejemplo')
    click('Eliminar ejemplo 2')
    click('Cancelar')
    expect(screen.getAllByLabelText('Cliente')).toHaveLength(2)
    click('Eliminar ejemplo 2')
    click('Eliminar')
    expect(screen.getByLabelText('Cliente')).toHaveValue('Buenas tardes')
    click('Activar ejemplo 1')
    expect(screen.getByRole('button', { name: 'Panda' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByText('Avisar y derivar')).toBeNull()
    expect(screen.getByText('Siempre pide confirmación')).toBeVisible()
    expect(screen.getByText('Antes de derivar')).toBeVisible()
  })
  it('mantiene los dos textos personalizados y exige confirmación incluso con una configuración anterior', () => {
    const onChange = vi.fn()
    render(<HandoffPanel profile={{...start, handoff_mode:'direct', handoff_prompt:'¿Me permites pasarte con el equipo?', handoff_notice:'Ya avisé.'}} onChange={onChange} />)
    expect(screen.getByRole('textbox',{name:'Antes de derivar'})).toHaveValue('¿Me permites pasarte con el equipo?')
    expect(screen.getByRole('textbox',{name:'Cuando acepta'})).toHaveValue('Ya avisé.')
    expect(screen.queryByText(/Al final de tu texto/)).toBeNull()
    fireEvent.change(screen.getByRole('textbox',{name:'Antes de derivar'}), {target:{value:'¿Confirmas?'}})
    expect(onChange).toHaveBeenCalledWith({handoff_mode:'confirm',handoff_prompt:'¿Confirmas?'})
  })
  it('permite aprobar cambios por fila y rechaza propuestas que cambian el acceso o las preferencias', () => {
    const draft: Profile = {
      ...start,
      dialogues: [{ id: '1', question: '¿Hola?', answer: 'Hola' }],
      memory_enabled: true,
    }
    const proposal = {
      message: 'Dos ejemplos',
      profile: {
        ...draft,
        handoff_mode: 'direct' as const,
        dialogues: [
          { id: '1', question: '¿Hola?', answer: 'Bienvenido' },
          { id: '2', question: '¿Qué tal?', answer: '¡Bien!' },
        ],
      },
    }
    expect(validProposal(proposal, draft)).toBe(true)
    expect(profileDiffers(proposal.profile, draft)).toBe(true)
    expect(validProposal({ ...proposal, profile: { ...proposal.profile, memory_enabled: false } }, draft)).toBe(false)
    expect(validProposal({ ...proposal, profile: { ...proposal.profile, event_ids: ['ajeno'] } }, draft)).toBe(false)
    const changes = draftChanges(draft, proposal.profile)
    expect(changes).toHaveLength(3)
    const next = selectedProfile(draft, proposal.profile, new Set(['example-1', 'handoff_mode']))
    expect(next.dialogues?.[0]).toEqual(draft.dialogues?.[0])
    expect(next.dialogues).toHaveLength(2)
    expect(next.handoff_mode).toBeUndefined()
  })
  it('el diseñador conserva los ajustes de contexto y no puede ampliarlos ni borrarlos', () => {
    const context = { recent: 4, compact: 0, recall: 0, minutes: 65 }
    const input = { ...start, conversation_context: context }
    const proposal = { message: 'Tono más cálido', profile: { ...input, personality: 'Saluda con calidez.' } }
    expect(validProposal(proposal, input)).toBe(true)
    expect(selectedProfile(input, proposal.profile, new Set(['personality'])).conversation_context).toEqual(context)
    for (const v of [undefined, defaultContext, { ...context, recall: 1 }, { ...context, minutes: -1 }]) {
      expect(validProposal({ ...proposal, profile: { ...proposal.profile, conversation_context: v } }, input)).toBe(false)
    }
  })
  it('muestra el presupuesto vigente y recalcula cuándo se compacta', () => {
    const onChange = vi.fn()
    const view = render(<MemorySettings profile={start} onChange={onChange} />)
    expect(screen.getByText(/Desde 9,000 tokens · 75 %/)).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Periodo de conversación' })).toHaveValue('10080')
    const volume = screen.getByRole('combobox', { name: 'Volumen de conversación' })
    expect(volume).toHaveValue('12000')
    fireEvent.change(volume, { target: { value: '8000' } })
    const next = { ...defaultContext, tokens: 8000 }
    expect(onChange).toHaveBeenLastCalledWith({ conversation_context: next })
    view.rerender(<MemorySettings profile={{ ...start, conversation_context: next }} onChange={onChange} />)
    expect(screen.getByText(/Desde 6,000 tokens · 75 %/)).toBeInTheDocument()
  })
  it('cambia y restablece solo el contexto sin alterar preferencias o periodos personalizados', () => {
    const conversation_context = { recent: 3, compact: 0, recall: 0, minutes: 90 }
    const onChange = vi.fn()
    render(<MemorySettings profile={{ ...start, conversation_context, memory_enabled: true }} onChange={onChange} />)
    const period = screen.getByRole('combobox', { name: 'Periodo de conversación' })
    expect(period).toHaveValue('90')
    fireEvent.change(period, { target: { value: '60' } })
    expect(onChange).toHaveBeenLastCalledWith({ conversation_context: { ...conversation_context, minutes: 60 } })
    const compact = screen.getByRole('slider', { name: 'Buscar en el historial' })
    expect(compact).toHaveAttribute('aria-valuetext', 'Desactivado')
    fireEvent.change(compact, { target: { value: '2' } })
    expect(onChange).toHaveBeenLastCalledWith({ conversation_context: { ...conversation_context, recall: 2 } })
    const volume = screen.getByRole('combobox', { name: /Volumen de conversación/ })
    fireEvent.change(volume, { target: { value: '16000' } })
    expect(onChange).toHaveBeenLastCalledWith({ conversation_context: { tokens: 16000, minutes: 90, recall: 0 } })
    click('Restablecer contexto predeterminado')
    expect(onChange).toHaveBeenLastCalledWith({ conversation_context: defaultContext })
    expect(screen.getByRole('switch', { name: 'Recordar preferencias' })).toBeChecked()
  })
  it('compara la agenda por contenido incluso cuando el servidor omite los valores opcionales', () => {
    const input = { ...start, articles: [{ id: '1', text: 'Texto', title: 'Charlas', disabled: false, until: '' }] }
    const profile = { ...start, articles: [{ id: '1', title: 'Charlas', text: 'Texto' }] }
    expect(profileDiffers(input, profile)).toBe(false)
    expect(validProposal({ message: 'OK', profile }, input)).toBe(true)
    profile.articles[0].text = 'Cambio ajeno'
    expect(validProposal({ message: 'OK', profile }, input)).toBe(false)
  })
  it('acepta la última fecha y distingue vigencias futuras, vencidas y pausadas', () => {
    const row = { id: 'x', title: 'Taller', text: 'Taller', from: '2027-01-01', until: '2027-01-11' }
    expect(articleStatus(row, '2026-12-31')).toBe('Programada')
    expect(articleStatus(row, '2027-01-11')).toBe('Vigente')
    expect(articleStatus(row, '2027-01-12')).toBe('Vencida')
    expect(articleStatus({ ...row, disabled: true }, '2027-01-11')).toBe('En pausa')
  })
  it('espera 500 ms y descarta la respuesta de una búsqueda anterior', async () => {
    vi.useFakeTimers()
    const make = (name: string) => ({
      success: true,
      data: { account_id: 'a', events: [{ id: '1', name, event_date: '2027-01-01T00:00:00Z' }] },
    })
    let finish: (result: ReturnType<typeof make>) => void = () => {}
    request
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finish = resolve
          })
      )
      .mockResolvedValueOnce(make('Nuevo'))
    render(<AgentAgenda profile={start} onChange={() => {}} account="a" user="u" />)
    click('Elegir eventos')
    await act(() => vi.advanceTimersByTimeAsync(0))
    fireEvent.change(screen.getByLabelText('Buscar eventos'), { target: { value: 'Nue' } })
    await act(() => vi.advanceTimersByTimeAsync(499))
    expect(request).toHaveBeenCalledTimes(1)
    await act(() => vi.advanceTimersByTimeAsync(1))
    expect(screen.getByText('Nuevo')).toBeVisible()
    await act(async () => finish(make('Anterior')))
    expect(screen.queryByText('Anterior')).toBeNull()
  })
  it('no revela extractos de otro chat ni de una respuesta mal formada al consultar el resumen', async () => {
    const secret = 'Otro chat'
    const memory = {
      enabled: false, preferences: {}, events: [], turns: [], version: 'v',
      summary: [{ question: secret, answer: 'Respuesta' }],
    }
    const data = { account_id: 'a', publication_id: 'p', chat_id: 'c', memory }
    request.mockResolvedValueOnce({ success: true, data: { ...data, chat_id: 'otro' } })
      .mockResolvedValueOnce({ success: true, data: { ...data, memory: { ...memory, summary: [{ question: secret }] } } })
    render(
      <ChatMemory account="a" bot="b" user="u" publication="p" chat="c" name="Test"
        onFailure={() => false} onLock={() => {}} back={() => {}} />
    )
    await screen.findByRole('alert')
    expect(screen.queryByText(/Otro chat/)).toBeNull()
    click('Actualizar')
    await screen.findByRole('alert')
    expect(screen.queryByText(/Otro chat/)).toBeNull()
    expect(screen.queryByRole('button', { name: 'Vaciar contexto' })).toBeNull()
  })
  it('exige confirmación y versión para olvidar sin modificar el chat', async () => {
    const response = {
      account_id: 'a',
      publication_id: 'p',
      chat_id: 'c',
      memory: { enabled: true, preferences: { language: 'en' }, events: [], turns: [], version: 'v' },
    }
    request.mockResolvedValue({ success: true, data: response })
    render(
      <ChatMemory
        account="a"
        bot="b"
        user="u"
        publication="p"
        chat="c"
        name="Test"
        onFailure={() => false}
        onLock={() => {}}
        back={() => {}}
      />
    )
    await screen.findByText('Olvidar todo')
    click('Olvidar todo')
    expect(request).toHaveBeenCalledTimes(1)
    click('Confirmar')
    await screen.findByText('Preferencias y contexto eliminados.')
    expect(request.mock.calls[1][0]).toBe('/api/ai-bots/b/conversations/c/memory')
    expect(JSON.parse(String(request.mock.calls[1][1]?.body))).toEqual({
      publication_id: 'p',
      action: 'forget',
      version: 'v',
      confirmed: true,
    })
  })
})
