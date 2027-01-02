import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState, type ComponentProps } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DesignChat } from './DesignChat'
import { ProgressPanel } from './DesignReview'
import { KnowledgeFields } from './KnowledgeFields'
import { RequestGuide } from './RequestGuide'
import { blankProfile, effectiveRequestPolicy, type Profile, type Snapshot } from './botStudio'
import { draftChanges, selectedProfile, validProposal } from './designProposal'
import { afterRuleEdit, knowledgeConflicts, requestSelectionError } from './designProfile'
import { newInstructionId } from './instructions'
import type { Result } from './useBotWorkspace'

const snapshot: Snapshot = {
  account_id: 'a',
  encryption_ready: true,
  model: 'gpt-6-luna',
  trial_limit: 1000,
  account_limit: 5000,
  max_bots: 20,
  state: { key_revision: 1, configured: true, requests: 0, trials: 0, lines: [], bots: [] },
}
const policyProfile = (): Profile => {
  const instructions = ['Recibe nombre, correo y fecha.', 'Edad y celular opcionales.', 'Una ficha por persona.'].map(
    (text) => ({ id: newInstructionId(), text })
  )
  return {
    ...blankProfile,
    instructions,
    request_policy: {
      enabled: true,
      purpose: 'event_interest',
      required: ['full_name', 'email', 'participation_date'],
      optional: ['age', 'mobile'],
      allow_companions: true,
      shared_when_explicit: ['email', 'participation_date'],
      instruction_ids: [instructions[0].id],
      optional_instruction_id: instructions[1].id,
      companion_instruction_id: instructions[2].id,
    },
  }
}
function studio(profile: Profile = blankProfile) {
  const ask = vi.fn<ComponentProps<typeof DesignChat>['onAsk']>()
  const apply = vi.fn()
  const view = (p: Profile) => (
    <DesignChat
      profile={p}
      snapshot={snapshot}
      visible
      busy={false}
      sending={false}
      stale={false}
      revision={8}
      onAsk={ask}
      onApply={apply}
      onPending={vi.fn()}
      onKey={vi.fn()}
    />
  )
  const ui = render(view(profile))
  const input = screen.getByLabelText('Instrucciones para configurar el asistente') as HTMLTextAreaElement
  const send = screen.getByLabelText('Enviar instrucciones a OpenAI')
  const fill = (value: string) => fireEvent.change(input, { target: { value } })
  return { input, send, fill, ask, apply, update: (p: Profile) => ui.rerender(view(p)), unmount: ui.unmount }
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('Configuración con IA y revisión', () => {
  it('explica la espera larga sin volver a anunciar el tiempo cada segundo', () => {
    vi.useFakeTimers()
    try {
      const clock = vi.spyOn(performance, 'now').mockReturnValue(10)
      const view = render(<ProgressPanel state={{ status: 'reviewing', rules: 'running', scenarios: 'running' }} />)
      expect(screen.queryByText(/puede tardar/)).toBeNull()
      clock.mockReturnValue(67010)
      act(() => { vi.advanceTimersByTime(1000) })
      expect(screen.getByText('1:07')).toHaveAttribute('datetime', 'PT67S')
      expect(screen.getByText(/conservas tus indicaciones/)).toBeVisible()
      view.rerender(<ProgressPanel state={{ status: 'synthesizing', rules: 'complete', scenarios: 'complete', waiting_for_capacity: true }} />)
      expect(screen.getByRole('status')).toHaveTextContent('Esperando un turno disponible')
      expect(screen.getByText(/límite por minuto/)).toBeVisible()
      expect(screen.getAllByText('Listo')).toHaveLength(2)
      view.rerender(<ProgressPanel state={{ status: 'synthesizing', rules: 'complete', scenarios: 'complete' }} />)
      expect(screen.queryByText(/límite por minuto/)).toBeNull()
      expect(screen.getByRole('status')).toHaveTextContent('Uniendo los hallazgos')
      expect(screen.getByRole('status')).not.toHaveTextContent('1:07')
      view.unmount()
      expect(vi.getTimerCount()).toBe(0)
    } finally {
      vi.useRealTimers()
    }
  })

  it('mantiene selección, foco y desplazamiento, respeta composición y no repite el envío', async () => {
    const { input, send, fill, ask } = studio()
    fill('A'.repeat(2001))
    expect(send).toBeDisabled()
    fill('Primera fila\nSegunda fila\nTercera fila')
    input.focus()
    input.setSelectionRange(2, 10, 'backward')
    input.scrollTop = 16
    fireEvent.click(screen.getByLabelText('Ampliar editor'))
    expect(input).toHaveFocus()
    expect([input.selectionStart, input.selectionEnd, input.selectionDirection, input.scrollTop]).toEqual([
      2,
      10,
      'backward',
      16,
    ])
    fireEvent.click(screen.getByLabelText('Contraer editor'))
    fireEvent.compositionStart(input)
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(ask).not.toHaveBeenCalled()
    fireEvent.compositionEnd(input)
    let finish: (result: Result) => void = () => {}
    ask.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        })
    )
    fireEvent.click(send)
    fireEvent.click(send)
    expect(ask).toHaveBeenCalledTimes(1)
    await act(async () => finish({ result: { status: 'failed', detail: 'El modelo no admite este esfuerzo.' } }))
    expect(await screen.findByRole('alert')).toHaveTextContent('El modelo no admite')
    expect(input.value).toContain('Tercera fila')
    expect(ask).toHaveBeenCalledTimes(1)
  })

  it('permite escoger una alternativa explícita sin tocar el perfil y retiene las capturas ante fallos', async () => {
    const make = vi.fn(() => 'blob:test-design')
    const release = vi.fn()
    vi.stubGlobal('URL', { createObjectURL: make, revokeObjectURL: release })
    const { input, send, fill, ask, unmount } = studio()
    const image = new File(['test'], 'captura.png', { type: 'image/png' })
    fireEvent.paste(input, { clipboardData: { files: [image] } })
    fill('Revisa la captura')
    expect(screen.getByText(/Oculta los datos personales/)).toBeVisible()
    fireEvent.click(screen.getByLabelText('Ampliar captura 1'))
    expect(screen.getByRole('dialog', { name: 'Captura 1' })).toBeVisible()
    fireEvent.click(screen.getByLabelText('Ver en tamaño real'))
    expect(screen.getByAltText('Vista previa de la captura 1')).toHaveClass('max-w-none')
    fireEvent.click(screen.getByText('Volver al editor'))
    expect(ask).not.toHaveBeenCalled()
    expect(input).toHaveValue('Revisa la captura')
    ask.mockResolvedValueOnce({ result: { status: 'failed', detail: 'Modelo no disponible.', choose_engine: true } })
    fireEvent.click(send)
    await screen.findByRole('alert')
    expect(release).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Cambiar el modelo de diseño' }))
    fireEvent.click(screen.getByRole('radio', { name: /Terra/ }))
    expect(ask).toHaveBeenCalledTimes(1)
    ask.mockResolvedValueOnce({ result: { proposal: { profile: blankProfile, message: 'Sin cambios.' } } })
    fireEvent.click(send)
    await screen.findByText('Sin cambios.')
    expect(ask.mock.calls[1][3]).toMatchObject({ engine: { model: 'gpt-6.1-terra', effort: 'none' }, files: [image] })
    expect(ask.mock.calls[1][0]).toEqual(blankProfile)
    expect(release).toHaveBeenCalledTimes(1)
    fireEvent.change(screen.getByLabelText('Seleccionar capturas'), { target: { files: [image] } })
    fireEvent.click(screen.getByLabelText('Retirar captura 1'))
    expect(release).toHaveBeenCalledTimes(2)
    fireEvent.paste(input, { clipboardData: { files: [image] } })
    unmount()
    expect(release).toHaveBeenCalledTimes(3)
  })

  it('conserva decisiones de otra ronda y evita resucitarlas tras una edición local', async () => {
    const { send, ask, fill, update } = studio()
    for (let i = 0; i < 6; i++) {
      ask.mockResolvedValueOnce({
        result: {
          proposal: {
            profile: blankProfile,
            message: 'Turno ' + i,
            clarification_scope: i === 0 ? 'Acompañantes' : '',
            resolved_scope: i === 1 ? 'Acompañantes' : '',
          },
        },
      })
      fill(i === 1 ? 'Correo y fecha' : 'Pregunta ' + i)
      fireEvent.click(send)
      await screen.findByText('Turno ' + i)
    }
    expect(ask.mock.calls[5][2]).toHaveLength(3)
    expect(ask.mock.calls[5][3].decisions[0]).toMatchObject({
      scope: 'Acompañantes',
      revision: 8,
      answer: 'Correo y fecha',
    })
    update({ ...blankProfile, name: 'Local' })
    fill('De nuevo')
    ask.mockResolvedValueOnce({ result: { status: 'failed', detail: 'Error del proveedor.' } })
    fireEvent.click(send)
    await screen.findByRole('alert')
    expect(ask.mock.calls[6][3].decisions).toHaveLength(0)
  })

  it('solo la revisión explícita usa varios revisores e identifica la parte pendiente', async () => {
    const { ask, apply } = studio()
    ask.mockResolvedValueOnce({
      result: {
        status: 'partial',
        missing: 'scenarios',
        detail: 'Se agotó el tiempo.',
        findings: [
          {
            source: 'instructions',
            number: 1,
            evidence: 'Recibe',
            effect: 'Falta un dato.',
            suggestion: 'Pídelo al final.',
          },
        ],
        proposal: { message: 'Ajusté el alcance.', profile: { ...blankProfile, name: 'Ana' } },
      },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Revisión profunda' }))
    await screen.findByText('Ajusté el alcance.')
    expect(ask.mock.calls[0][3].deep).toBe(true)
    expect(screen.getByText(/Falta completar/)).toHaveTextContent('Conversaciones de prueba')
    fireEvent.click(screen.getByRole('button', { name: /Revisión parcial/ }))
    expect(screen.getByText('Pídelo al final.')).toBeVisible()
    fireEvent.click(screen.getByText('Revisar 1 cambio'))
    fireEvent.click(screen.getByLabelText('Editar propuesta de nombre'))
    fireEvent.change(screen.getByLabelText('Editar nombre'), { target: { value: 'Ana del Río' } })
    fireEvent.click(screen.getByText('Listo'))
    fireEvent.click(screen.getByText('Aplicar al borrador'))
    expect(apply).toHaveBeenCalledWith({ ...blankProfile, name: 'Ana del Río' })
  })
  it('permite corregir una propuesta tras editar el borrador sin reutilizar una decisión antigua', async () => {
    const { ask, fill, send, update } = studio()
    ask.mockResolvedValueOnce({
      result: { proposal: { profile: { ...blankProfile, name: 'Mía' }, message: 'Cambia el nombre.' } },
    })
    fill('Elige otro nombre')
    fireEvent.click(send)
    fireEvent.click(await screen.findByText('Revisar 1 cambio'))
    fireEvent.click(screen.getByLabelText('Editar propuesta de nombre'))
    expect(screen.getByText('Aplicar al borrador')).toBeDisabled()
    const changed = { ...blankProfile, name: 'María' }
    update(changed)
    ask.mockResolvedValueOnce({ result: { proposal: { profile: changed, message: 'Mantén tu cambio.' } } })
    fill('Revisa otra vez')
    expect(send).toBeEnabled()
    fireEvent.click(send)
    await screen.findByText('Mantén tu cambio.')
    expect(ask.mock.calls[1].slice(0, 3)).toEqual([changed, 'Revisa otra vez', []])
  })

  it('nombra a ambos revisores si fallan y no ofrece aplicar un resultado ausente', async () => {
    const { ask } = studio()
    ask.mockResolvedValueOnce({
      result: { status: 'failed', rules: 'failed', scenarios: 'failed', detail: 'Cupo agotado.' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Revisión profunda' }))
    const failure = await screen.findByRole('alert')
    expect(failure).toHaveTextContent('reglas y excepciones')
    expect(failure).toHaveTextContent('conversaciones de prueba')
    expect(screen.queryByText('Aplicar al borrador')).toBeNull()
  })
})

describe('Instrucciones e información verificada', () => {
  it('el diseñador conserva la reserva de Agenda sin poder activarla ni cambiar el recordatorio', () => {
    const profile = { ...policyProfile(), sessions: [{ id: 'one', activity_id: 'a', title: 'Taller',
      starts_at: '2035-01-01T00:00:00Z', auto_reserve: true, manual_reminder: true }] }
    const proposal = { profile, message: 'Conserva las reglas.' }
    expect(validProposal(proposal, profile)).toBe(true)
    expect(validProposal(proposal, { ...profile, sessions: [{ ...profile.sessions[0], manual_reminder: false }] })).toBe(false)
    expect(validProposal(proposal, { ...profile, sessions: [{ ...profile.sessions[0], auto_reserve: false, manual_reminder: false }] })).toBe(false)
  })

  it('inhabilita las capacidades vinculadas a cada regla sin restaurarlas desde el historial', () => {
    const p = policyProfile()
    const rows = p.instructions!
    const limited = afterRuleEdit(p, [rows[0], { ...rows[1], disabled: true }, rows[2]])
    expect(effectiveRequestPolicy(limited)?.optional).toEqual([])
    const removed = afterRuleEdit(p, [rows[0], rows[2]])
    expect(effectiveRequestPolicy({ ...removed, instructions: rows })?.optional).toEqual([])
    const single = afterRuleEdit(p, [rows[0], rows[1]])
    expect(effectiveRequestPolicy(single)?.allow_companions).toBe(false)
    expect(effectiveRequestPolicy(afterRuleEdit(p, rows.slice(1)))).toBeUndefined()
    const choose = vi.fn()
    const agenda = vi.fn()
    render(<RequestGuide profile={limited} previous={p} accepted={false} review onAccept={choose} onDesign={vi.fn()} onAgenda={agenda} />)
    fireEvent.click(screen.getByRole('button', { name: 'Configurar reservas en Agenda' }))
    expect(agenda).toHaveBeenCalledOnce()
    expect(screen.getByRole('status')).toHaveTextContent('Una regla vinculada')
    fireEvent.click(screen.getByRole('checkbox'))
    expect(choose).toHaveBeenCalledWith(true)
  })
  it('bloquea propuestas que autorizan campos indebidos o separan permisos de sus reglas', () => {
    const p = policyProfile()
    expect(validProposal({ message: 'Propuesta', profile: p }, blankProfile)).toBe(true)
    const exclude = new Set([p.instructions![0].id])
    expect(requestSelectionError(blankProfile, p, exclude)).toContain('juntos')
    expect(
      validProposal({ message: 'Propuesta', profile: selectedProfile(blankProfile, p, exclude) }, blankProfile)
    ).toBe(false)
    for (const key of ['mobile', 'age', 'dob', 'password', 'city']) {
      expect(
        validProposal(
          { message: 'Propuesta', profile: { ...p, request_policy: { ...p.request_policy!, required: [key] } } },
          blankProfile
        )
      ).toBe(false)
    }
    expect(
      validProposal(
        { message: 'Propuesta', profile: { ...p, voice: 'nueva_acropolis@1.0.0-propuesta.1' } },
        blankProfile
      )
    ).toBe(false)
    expect(draftChanges(blankProfile, p)[0].after).toContain('Participación')
  })
  it('convierte 8000 caracteres íntegros, exige confirmar al vaciar y permite deshacer', async () => {
    const knowledge = 'Á'.repeat(3999) + '\n\n' + 'ú'.repeat(3999)
    const save = vi.fn()
    function Form() {
      const [profile, setProfile] = useState({ ...blankProfile, knowledge })
      return (
        <KnowledgeFields
          profile={profile}
          onChange={(patch) => {
            save(patch)
            setProfile({ ...profile, ...patch })
          }}
        />
      )
    }
    render(<Form />)
    expect(screen.getByLabelText('Información verificada')).toHaveValue(knowledge)
    fireEvent.click(screen.getByText('Convertir en entrada'))
    expect(screen.getByLabelText('Contenido')).toHaveValue(knowledge)
    expect(save.mock.calls[0][0].knowledge).toBe('')
    expect(screen.getByText('Añadir entrada')).toBeDisabled()
    fireEvent.click(screen.getByText('Eliminar'))
    expect(save).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByText('Confirmar eliminación'))
    expect(save).toHaveBeenLastCalledWith({ knowledge: '', knowledge_entries: [] })
    fireEvent.click(screen.getByText('Deshacer eliminación'))
    await waitFor(() => expect(save.mock.calls[2][0].knowledge_entries[0].text).toBe(knowledge))
  })
  it('conserva filas ajenas, estados e identidades al modificar una entrada', () => {
    const entries = ['Ubicación', 'Horarios', 'Precios'].map((title, i) => ({
      title,
      id: newInstructionId(),
      text: String(i),
      disabled: i === 2,
    }))
    const p = { ...blankProfile, knowledge_entries: entries }
    const next = { ...p, knowledge_entries: entries.map((row, i) => (i === 1 ? { ...row, text: '9 h' } : row)) }
    const changes = draftChanges(p, next)
    expect(changes).toHaveLength(1)
    expect(selectedProfile(p, next, new Set([changes[0].id]))).toEqual(p)
    expect(validProposal({ message: 'Ajustar', profile: next }, p)).toBe(true)
    expect(validProposal({ message: 'Ajustar', profile: { ...next, knowledge_entries: entries.slice(1) } }, p)).toBe(
      false
    )
    expect(
      validProposal(
        {
          message: 'Ajustar',
          profile: {
            ...next,
            knowledge_entries: [...entries, { id: newInstructionId(), title: 'Otros', text: entries[2].text }],
          },
        },
        p
      )
    ).toBe(false)
    expect(knowledgeConflicts([...entries, { ...entries[1], id: newInstructionId(), text: '13 h' }])).toHaveLength(1)
  })
  it('mantiene el tono heredado solo cuando la voz interna ya está en el perfil', () => {
    const inherited: Profile = { ...blankProfile, tone: 'inherit' }
    const source = { ...blankProfile, voice: 'nueva_acropolis@1.0.0-propuesta.1' }
    expect(validProposal({ message: 'Heredar', profile: inherited }, blankProfile)).toBe(false)
    expect(validProposal({ message: 'Heredar', profile: { ...inherited, voice: source.voice } }, source)).toBe(true)
  })
  it('empieza una entrada en blanco sin mover el foco ni añadir texto histórico', () => {
    const save = vi.fn()
    function Form() {
      const [profile, setProfile] = useState<Profile>(blankProfile)
      return (
        <KnowledgeFields
          profile={profile}
          onChange={(patch) => {
            save(patch)
            setProfile({ ...profile, ...patch })
          }}
        />
      )
    }
    render(<Form />)
    const area = screen.getByLabelText('Información verificada')
    area.focus()
    expect(save).not.toHaveBeenCalled()
    fireEvent.change(area, { target: { value: 'Jueves' } })
    fireEvent.change(area, { target: { value: 'Jueves y viernes' } })
    expect(area).toHaveFocus()
    expect(save.mock.calls[1][0].knowledge_entries[0].id).toBe(save.mock.calls[0][0].knowledge_entries[0].id)
    expect(save.mock.calls[1][0].knowledge_entries[0].text).toBe('Jueves y viernes')
    expect(save.mock.calls[1][0].knowledge).toBe('')
    expect(screen.queryByText('Información anterior')).toBeNull()
  })
})
