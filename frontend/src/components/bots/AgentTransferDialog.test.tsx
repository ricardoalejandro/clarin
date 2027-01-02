import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import AgentTransferDialog from './AgentTransferDialog'
import { NewAgentSources } from './AgentTransferSections'
import { changeSection, emptyChoice, rowCapacity } from './agentTransfer'
import { blankProfile, type Assistant, type Snapshot } from './botStudio'

vi.mock('@/lib/api', () => ({ api: vi.fn() }))
const request = vi.mocked(api)
const button = (name: string) => screen.getByRole('button', { name })
const check = (name: string) => screen.getByRole('checkbox', { name })
const response = (body: Record<string, unknown>) => ({ success: true, data: { success: true, account_id: 'alpha', ...body } })
const policy = { enabled: true, purpose: 'event_interest', required: ['email'], optional: [], instruction_ids: ['source'], allow_companions: false, shared_when_explicit: [] }
const row = { id: 'source', text: 'Solicita correo para la inscripción.' }
const template = {
  template: 'nueva_acropolis', version: '1.0.0-propuesta.1', editable_instructions: [{ key: 'registro', text: row.text }],
  proposed_request_policy: policy,
}
const profile = { ...blankProfile, name: 'Demo', voice: 'nueva_acropolis@1', request_policy: policy, instructions: [row], knowledge: 'Horario local', examples: 'Hola' }
const assistant: Assistant = {
  profile, id: 'draft', revision: 6, publication: null, tested: false,
  usage: { requests: 0, sent: 0, handoffs: 0, incidents: 0, last_state: '', last_at: null },
}
const parts = { voice: { version: 'nueva_acropolis@1' }, requests: { policy, rows: [row] } }
const file = { format: 'clarin-agent', schema_version: 1, signature: 'signed', sections: parts }

function setup(mode: 'catalog' | 'export' | 'import', bot?: Assistant, catalog = false) {
  const onSaved = vi.fn().mockResolvedValue(undefined)
  const onClose = vi.fn(), onAccessFailure = vi.fn().mockReturnValue(false)
  const snapshot: Snapshot = {
    account_id: 'alpha', model: 'gpt-6-luna', encryption_ready: true, account_limit: 1000, max_bots: 20, trial_limit: 100,
    state: { key_revision: 3, configured: true, catalog_enabled: catalog, requests: 0, trials: 0, lines: [], bots: bot ? [bot] : [] },
  }
  const view = render(<AgentTransferDialog snapshot={snapshot} mode={mode} bot={bot} user="operator" unsaved={false}
    onSaved={onSaved} onClose={onClose} onAccessFailure={onAccessFailure} />)
  return { onSaved, onClose, onAccessFailure, ...view }
}

function choose(value: unknown = file) {
  const body = JSON.stringify(value)
  const item = new File([body], 'prueba.json', { type: 'application/json' })
  Object.defineProperty(item, 'text', { value: () => Promise.resolve(body) })
  fireEvent.change(screen.getByLabelText('Elegir archivo de agente'), { target: { files: [item] } })
}

afterEach(() => { cleanup(); vi.resetAllMocks(); vi.restoreAllMocks() })

describe('Catálogo y archivos de agentes', () => {
  it('mantiene acceso inmediato al borrador en blanco y a archivos sin permiso oficial', () => {
    const onStart = vi.fn()
    const view = render(<NewAgentSources catalog={false} onStart={onStart} />)
    expect(screen.queryByText(/Nueva Acrópolis/)).not.toBeInTheDocument()
    fireEvent.click(button('Empezar en blanco'))
    fireEvent.click(button('Importar archivo'))
    view.rerender(<NewAgentSources catalog onStart={onStart} />)
    fireEvent.click(button('Importar skill Nueva Acrópolis'))
    expect(onStart.mock.calls).toEqual([['blank'], ['import'], ['catalog']])
    expect(request).not.toHaveBeenCalled()
  })

  it('consulta la plantilla sin crear agentes y guarda una sola vez con nombre y permiso de sesión', async () => {
    request.mockResolvedValueOnce(response({ templates: [template], token: 'ticket', key_revision: 3 }))
      .mockResolvedValueOnce(response({ bot_id: 'saved' }))
    const { onSaved } = setup('catalog')
    await screen.findByText('Base de voz de Nueva Acrópolis')
    expect(button('Crear borrador')).toBeDisabled()
    expect(request).toHaveBeenCalledTimes(1)
    fireEvent.change(screen.getByLabelText('Nombre del nuevo agente'), { target: { value: 'Alfa' } })
    const save = button('Crear borrador')
    fireEvent.click(save)
    fireEvent.click(save)
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('saved'))
    expect(request).toHaveBeenCalledTimes(2)
    const [path, opts] = request.mock.calls[1]
    expect(path).toBe('/api/ai-bots/templates/nueva_acropolis/draft')
    expect(opts?.headers).toMatchObject({ 'X-Requested-With': 'Clarin-Bots-alpha-operator' })
    expect(JSON.parse(String(opts?.body))).toMatchObject({ name: 'Alfa', token: 'ticket', key_revision: 3, version: template.version })
  })

  it('no usa una vista previa de otra cuenta ni una respuesta tardía del diálogo cerrado', async () => {
    request.mockResolvedValueOnce(response({ templates: [template], token: 'ticket', key_revision: 3, account_id: 'beta' }))
    const first = setup('catalog')
    await screen.findByRole('alert')
    expect(screen.queryByText('Base de voz de Nueva Acrópolis')).not.toBeInTheDocument()
    first.unmount()
    let finish!: () => void
    request.mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve(response({ templates: [template], token: 'ticket', key_revision: 3 })) }))
    const second = setup('catalog')
    second.unmount()
    expect(request.mock.calls[1][1]?.signal?.aborted).toBe(true)
    await act(async () => finish())
    expect(second.onSaved).not.toHaveBeenCalled()
    expect(second.onAccessFailure).not.toHaveBeenCalled()
  })

  it('compara la versión guardada con la plantilla solo con acceso y conserva la selección', async () => {
    const noAccess = setup('export', assistant)
    expect(screen.queryByText('Comparar con la plantilla')).not.toBeInTheDocument()
    noAccess.unmount()
    request.mockResolvedValueOnce(response({ templates: [template], source_rows: { registro: 'source' } }))
    const { onSaved } = setup('export', { ...assistant, profile: { ...profile, instructions: [{ ...row, text: 'Texto local.' }] } }, true)
    fireEvent.click(check('Base de voz'))
    fireEvent.click(button('Comparar con la plantilla'))
    await screen.findByText('Personalizada')
    expect(screen.getByText('Texto local.')).toBeInTheDocument()
    expect(screen.getByText(row.text)).toBeInTheDocument()
    expect(request.mock.calls[0][0]).toBe('/api/ai-bots/templates?bot_id=draft&revision=6')
    expect(onSaved).not.toHaveBeenCalled()
    fireEvent.click(button('Volver al archivo'))
    expect(check('Base de voz')).toBeChecked()
    expect(request).toHaveBeenCalledTimes(1)
  })

  it('si el borrador coincide conserva su prueba y evita enviar una confirmación innecesaria', async () => {
    request.mockResolvedValueOnce(response({ available: ['voice'], sections: parts }))
      .mockResolvedValueOnce(response({ draft: profile, same_draft: true, token: 'checked' }))
    const { onClose, onSaved } = setup('import', assistant)
    choose()
    await screen.findByText('Base de voz')
    fireEvent.click(check('Base de voz'))
    fireEvent.click(button('Comparar'))
    await screen.findByText('Sin cambios')
    fireEvent.click(button('Cerrar'))
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(onSaved).not.toHaveBeenCalled()
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('exige aceptar la recogida y compara antes de confirmar sin marcar la voz por defecto', async () => {
    request.mockResolvedValueOnce(response({ available: ['voice', 'requests'], sections: parts }))
      .mockResolvedValueOnce(response({ draft: { ...profile, voice: undefined }, token: 'checked' }))
      .mockResolvedValueOnce(response({ bot_id: 'beta-draft' }))
    const { onSaved } = setup('import')
    fireEvent.change(screen.getByLabelText('Nombre del nuevo agente'), { target: { value: 'Beta' } })
    choose()
    await screen.findByText('Reglas de solicitudes')
    expect(check('Base de voz')).not.toBeChecked()
    fireEvent.click(check('Reglas de solicitudes'))
    expect(button('Comparar')).toBeDisabled()
    fireEvent.click(check('Acepto estas reglas de recogida de datos para el borrador'))
    fireEvent.click(button('Comparar'))
    await screen.findByText('Revisar cambios')
    expect(onSaved).not.toHaveBeenCalled()
    fireEvent.click(button('Crear borrador'))
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('beta-draft'))
    const [path, opts] = request.mock.calls[2]
    expect(path).toBe('/api/ai-bots/transfer/confirm')
    expect(JSON.parse(String(opts?.body))).toMatchObject({
      selection: { sections: ['requests'], accept_policy: true }, target: { revision: 0, key_revision: 3 }, token: 'checked', name: 'Beta',
    })
  })

  it('no permite sobreescribir reglas locales sin elegir reemplazo ni aceptar una selección modificada', async () => {
    request.mockResolvedValueOnce(response({ available: ['voice', 'requests'], sections: parts }))
      .mockResolvedValueOnce(response({ draft: profile, token: 'validated' }))
    setup('export', assistant)
    fireEvent.click(button('Importar archivo'))
    choose()
    await screen.findByText('Reglas de solicitudes')
    fireEvent.click(check('Reglas de solicitudes'))
    fireEvent.click(check('Acepto estas reglas de recogida de datos para el borrador'))
    expect(button('Comparar')).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /Reemplazar reglas/ }))
    fireEvent.click(button('Comparar'))
    await screen.findByText('Revisar cambios')
    expect(JSON.parse(String(request.mock.calls[1][1]?.body))).toMatchObject({
      target: { bot_id: 'draft', revision: 6, key_revision: 3 }, selection: { replace: ['requests'] },
    })
    fireEvent.click(button('Atrás'))
    fireEvent.click(check('Reglas de solicitudes'))
    expect(button('Comparar')).toBeDisabled()
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('muestra antes de descargar solo las secciones elegidas de la revisión guardada', async () => {
    request.mockResolvedValueOnce(response({ file: { ...file, sections: { voice: parts.voice } } }))
    setup('export', assistant)
    fireEvent.click(check('Ejemplos ficticios'))
    expect(button('Revisar archivo')).toBeDisabled()
    fireEvent.click(check('Ejemplos ficticios'))
    fireEvent.click(check('Base de voz'))
    fireEvent.click(button('Revisar archivo'))
    await screen.findByText(/Cualquier persona que reciba/)
    expect(button('Descargar archivo')).toBeEnabled()
    expect(screen.queryByText('Reglas de solicitudes')).not.toBeInTheDocument()
    expect(JSON.parse(String(request.mock.calls[0][1]?.body))).toEqual({
      revision: 6, key_revision: 3, sections: ['voice'], fictional_examples: false,
    })
  })

  it('no envía un JSON ajeno ni lo previsualiza como si fuera confianza local', async () => {
    setup('import')
    choose({ arbitrary: 'private' })
    await screen.findByRole('alert')
    expect(request).not.toHaveBeenCalled()
  })

  it('una copia externa nunca sobrescribe y exige revisión y aceptación independientes', async () => {
    request.mockResolvedValueOnce({ success: false, status: 422, data: { account_id: 'alpha', external_available: true } })
      .mockResolvedValueOnce(response({ external_copy: true, voice_excluded: true, available: ['requests'], sections: { requests: parts.requests } }))
      .mockResolvedValueOnce(response({ external_copy: true, draft: { ...profile, voice: undefined }, token: 'external-review' }))
      .mockResolvedValueOnce(response({ bot_id: 'new-copy' }))
    const { onSaved } = setup('import', assistant)
    choose()
    const retry = await screen.findByRole('button', { name: 'Revisar como copia externa' })
    expect(request).toHaveBeenCalledTimes(1)
    expect(button('Comparar')).toBeDisabled()
    expect(screen.queryByText(row.text)).not.toBeInTheDocument()
    fireEvent.click(retry)
    await screen.findByText(/Se omitió la voz de Nueva Acrópolis/)
    expect(screen.queryByLabelText('Destino del archivo')).not.toBeInTheDocument()
    expect(screen.queryByRole('checkbox', { name: 'Base de voz' })).not.toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Nombre del nuevo agente'), { target: { value: 'Prueba externa' } })
    fireEvent.click(button('Seleccionar todo'))
    expect(button('Comparar')).toBeDisabled()
    fireEvent.click(check('Acepto estas reglas de recogida de datos para el borrador'))
    fireEvent.click(button('Comparar'))
    const accept = await screen.findByRole('checkbox', { name: /He revisado el contenido/ })
    expect(button('Crear borrador')).toBeDisabled()
    expect(onSaved).not.toHaveBeenCalled()
    fireEvent.click(accept)
    fireEvent.click(button('Crear borrador'))
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('new-copy'))
    const payloads = request.mock.calls.map(([,opts]) => JSON.parse(String(opts?.body)))
    expect(payloads[0].external_copy).toBeUndefined()
    expect(payloads[0].target.bot_id).toBe('draft')
    for (const body of payloads.slice(1)) {
      expect(body.external_copy).toBe(true)
      expect(body.target).toEqual({ revision: 0, key_revision: 3 })
      expect(body.file).toEqual(file)
    }
    expect(payloads[3]).toMatchObject({ name: 'Prueba externa', reviewed_external: true, token: 'external-review',
      selection: { accept_policy: true, sections: ['requests'], replace: [] } })
  })

  it('tras un corte al guardar conserva la revisión y reintenta la misma operación sin duplicar la copia', async () => {
    const sections = { knowledge: { text: 'Taller de prueba' } }
    request.mockResolvedValueOnce({ success: false, status: 422, data: { account_id: 'alpha', external_available: true } })
      .mockResolvedValueOnce(response({ external_copy: true, available: ['knowledge'], sections }))
      .mockResolvedValueOnce(response({ external_copy: true, draft: { ...blankProfile, name: 'Copia', knowledge: sections.knowledge.text }, token: 'reviewed' }))
      .mockResolvedValueOnce({ success: false, status: 503 })
      .mockResolvedValueOnce(response({ bot_id: 'saved' }))
    const { onSaved } = setup('import')
    choose({ ...file, sections })
    fireEvent.click(await screen.findByRole('button', { name: 'Revisar como copia externa' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Seleccionar todo' }))
    fireEvent.change(screen.getByLabelText('Nombre del nuevo agente'), { target: { value: 'Copia' } })
    fireEvent.click(button('Comparar'))
    fireEvent.click(await screen.findByRole('checkbox', { name: /He revisado el contenido/ }))
    fireEvent.click(button('Crear borrador'))
    expect(await screen.findByRole('alert')).toHaveTextContent('No se pudo confirmar el guardado')
    expect(onSaved).not.toHaveBeenCalled()
    fireEvent.click(button('Crear borrador'))
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('saved'))
    expect(onSaved).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledTimes(5)
    expect(request.mock.calls[3][1]?.body).toBe(request.mock.calls[4][1]?.body)
  })

  it('no usa el permiso de copia de otra cuenta y vuelve al flujo normal al cambiar de archivo', async () => {
    request.mockResolvedValueOnce({ success: false, status: 422, data: { account_id: 'beta', external_available: true } })
      .mockResolvedValueOnce({ success: false, status: 422, data: { account_id: 'alpha', external_available: true } })
      .mockResolvedValueOnce(response({ available: ['voice'], sections: parts }))
    setup('import')
    choose()
    await screen.findByRole('alert')
    expect(screen.queryByText('Revisar como copia externa')).not.toBeInTheDocument()
    choose()
    await screen.findByText('Revisar como copia externa')
    choose()
    await screen.findByRole('checkbox', { name: 'Base de voz' })
    expect(screen.queryByText('Revisar como copia externa')).not.toBeInTheDocument()
    expect(JSON.parse(String(request.mock.calls[2][1]?.body)).external_copy).toBeUndefined()
  })

  it('explica la capacidad y permite quitar filas o reemplazar únicamente las generales', () => {
    const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ id: String(i), text: String(i) }))
    const before = { ...blankProfile, instructions: rows(17) }
    const incoming = { ...blankProfile, instructions: rows(8) }
    const choice = changeSection(emptyChoice(), 'instructions')
    expect(rowCapacity(before, incoming, choice)).toContain('Caben 3 instrucciones')
    expect(rowCapacity(before, incoming, { ...choice, skip_rows: ['0', '1', '2', '3', '4'] })).toBe('')
    expect(rowCapacity(before, incoming, { ...choice, replace: ['instructions'] })).toBe('')
  })
})
