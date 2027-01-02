import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ExpandableObservationText } from '@/components/observations/ExpandableObservationText'
import ProgramAttendanceObservationSummary from '@/components/programs/ProgramAttendanceObservationSummary'
import ProgramParticipantMobileDetail from '@/components/ProgramParticipantMobileDetail'
import * as client from '@/lib/api'
import type { Contact } from '@/types/contact'
import type { ProgramParticipant } from '@/types/program'
import { ObservationListHistory, ObservationListPreview } from './ObservationListPreview'

const first = { id: '1', notes: '(sinc) Inicio\nLínea 2\nFinal 👋', type: 'note', created_at: '2026-12-29T00:00:00Z' }
const second = { ...first, id: '2', notes: 'Confirmado', type: 'call' }
const third = { ...first, id: '3', notes: 'Respuesta anterior' }
const measures = new Set<() => void>()
let height = 48

beforeEach(() => {
  height = 48
  const style = window.getComputedStyle.bind(window)
  vi.spyOn(window, 'getComputedStyle').mockImplementation(node => {
    const result = style(node)
    if (node.tagName === 'P') result.lineHeight = '16px'
    return result
  })
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(32)
  vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockImplementation(function (this: Element) {
    return this.textContent?.startsWith('Inicio') ? height : 16
  })
  vi.stubGlobal('ResizeObserver', class {
    constructor(private measure: () => void) {}
    observe() { measures.add(this.measure) }
    disconnect() { measures.delete(this.measure) }
  })
  vi.stubGlobal('IntersectionObserver', class { observe() {} disconnect() {} })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  measures.clear()
})

describe('Vista previa de observaciones en las listas de Eventos y Leads', () => {
  it('abre un enlace de una observación formateada sin disparar la fila', () => {
    const onRow = vi.fn()
    render(<div onClick={onRow}><ObservationListPreview onHistory={vi.fn()}
      entries={[{ ...second, notes: 'Consulta https://example.org/agenda', formatted: true }]} /></div>)
    fireEvent.click(screen.getByRole('link', { name: 'https://example.org/agenda' }))
    expect(onRow).not.toHaveBeenCalled()
  })

  it('expande una sola nota sin abrir el historial ni activar la fila y conserva su texto completo', () => {
    const onHistory = vi.fn()
    const onRow = vi.fn()
    render(<div onClick={onRow}><ObservationListPreview entries={[first]} onHistory={onHistory} /></div>)
    const more = screen.getByRole('button', { name: 'Ver más', expanded: false })
    const note = document.getElementById(more.getAttribute('aria-controls')!)
    expect(note).toHaveClass('line-clamp-2')
    expect(note?.textContent).toBe('Inicio\nLínea 2\nFinal 👋')
    fireEvent.click(more)
    expect(note).not.toHaveClass('line-clamp-2')
    fireEvent.click(screen.getByRole('button', { name: 'Ver menos', expanded: true }))
    expect(note).toHaveClass('line-clamp-2')
    expect(onHistory).not.toHaveBeenCalled()
    expect(onRow).not.toHaveBeenCalled()
  })

  it('mantiene por separado el historial y el límite de observaciones visibles', () => {
    const entries = [first, second, third]
    const onHistory = vi.fn()
    const { rerender } = render(<ObservationListPreview entries={entries} onHistory={onHistory} />)
    expect(screen.queryByText(third.notes)).toBeNull()
    expect(screen.getAllByRole('button', { name: 'Ver más' })).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: 'Ver 3 observaciones' }))
    expect(onHistory).toHaveBeenCalledTimes(1)
    rerender(<ObservationListPreview entries={entries} limit={10} onHistory={onHistory} />)
    expect(screen.getByText(third.notes)).toBeVisible()
  })

  it('recalcula al cambiar el ancho y libera la observación al salir de la lista virtual', () => {
    height = 32
    const { unmount } = render(<ObservationListPreview entries={[first]} onHistory={vi.fn()} />)
    expect(screen.queryByRole('button')).toBeNull()
    height = 48
    act(() => measures.forEach(measure => measure()))
    fireEvent.click(screen.getByRole('button', { name: 'Ver más' }))
    height = 32
    act(() => measures.forEach(measure => measure()))
    expect(screen.queryByRole('button')).toBeNull()
    unmount()
    expect(measures.size).toBe(0)
  })

  it('no hereda la expansión en otra observación ni después de una edición', () => {
    const onHistory = vi.fn()
    const { rerender } = render(<ObservationListPreview entries={[first]} onHistory={onHistory} />)
    fireEvent.click(screen.getByRole('button', { name: 'Ver más' }))
    rerender(<ObservationListPreview entries={[{ ...first, notes: 'Inicio actualizado' }]} onHistory={onHistory} />)
    expect(screen.getByRole('button', { name: 'Ver más' })).toBeVisible()
    rerender(<ObservationListPreview entries={[second]} onHistory={onHistory} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('respeta el formato elegido y deja literales las observaciones anteriores', () => {
    const entry = { ...first, notes: 'Inicio *resaltado*\n- línea dos\n- línea tres' }
    const { rerender } = render(<ObservationListPreview entries={[entry]} onHistory={vi.fn()} />)
    expect(screen.getByText(/Inicio \*resaltado\*/)).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Ver más' }))
    rerender(<ObservationListPreview entries={[{ ...entry, formatted: true }]} onHistory={vi.fn()} />)
    const highlight = screen.getByText('resaltado')
    expect(highlight.tagName).toBe('STRONG')
    expect(highlight.closest('p')).toHaveClass('max-h-[2lh]')
    fireEvent.click(screen.getByRole('button', { name: 'Ver más' }))
    expect(highlight.closest('p')).not.toHaveClass('max-h-[2lh]')
    expect(screen.getByText('línea tres')).toBeVisible()
  })
})

describe('Historial de la fila seleccionada', () => {
  const props = { name: 'Ana', onClose: vi.fn(), onObservationChange: vi.fn() }

  it.each([
    { label: 'un lead', ids: { leadId: 'lead-1' }, endpoint: '/api/leads/lead-1/interactions?' },
    { label: 'un participante', ids: { participantId: 'p', eventId: 'e', contactId: 'c' }, endpoint: '/api/interactions?participant_id=p&' },
  ])('carga 201 notas de $label sin duplicarlas y conserva el historial al refrescar la fila', async ({ ids, endpoint }) => {
    const entries = Array.from({ length: 200 }, (_, index) => ({ ...second, id: String(index) }))
    const query = vi.spyOn(client, 'api')
      .mockResolvedValueOnce({ success: true, data: { success: true, interactions: entries } })
      .mockResolvedValueOnce({ success: true, data: { success: true, interactions: [entries[199], { ...second, id: 'older' }] } })
    const view = render(<ObservationListPreview entries={entries.slice(0, 5)} onHistory={vi.fn()} />)
    expect(query).not.toHaveBeenCalled()
    view.rerender(<ObservationListHistory {...props} {...ids} />)
    expect(await screen.findByText('Ana · 201 registros')).toBeVisible()
    view.rerender(<ObservationListHistory {...props} {...ids} onObservationChange={vi.fn()} />)
    expect(screen.getByText('Ana · 201 registros')).toBeVisible()
    expect(query.mock.calls.map(([url]) => url)).toEqual([
      endpoint + 'limit=200&offset=0',
      endpoint + 'limit=200&offset=200',
    ])
  })

  it('reintenta por participante sin mezclar contactos, y cancela la consulta al cerrar', async () => {
    const query = vi.spyOn(client, 'api').mockResolvedValueOnce({ success: false })
      .mockImplementationOnce(() => new Promise<never>(() => {}))
    const view = render(<ObservationListHistory {...props} participantId="p" eventId="e" contactId="c" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Reintentar' }))
    expect(query.mock.calls.map(([url]) => url)).toEqual(Array(2).fill('/api/interactions?participant_id=p&limit=200&offset=0'))
    const signal = query.mock.calls[1][1]?.signal
    expect(signal?.aborted).toBe(false)
    view.unmount()
    expect(signal?.aborted).toBe(true)
  })
})

describe('Otras vistas de observaciones', () => {
  it('contrae las notas extensas del detalle móvil sin pedir de nuevo el historial', async () => {
    height = 64
    const note = { ...first, notes: 'Inicio *jueves*\nTarde\nViernes\nFinal', formatted: true }
    const request = vi.fn().mockResolvedValue(Response.json({ success: true, interactions: [note] }))
    vi.stubGlobal('fetch', request)
    render(<ProgramParticipantMobileDetail participantId="person" participantStatus="active" programId="program"
      contact={{ id: 'contact', name: 'Ana' } as Contact} onClose={vi.fn()} />)
    const highlight = await screen.findByText('jueves')
    expect(highlight.tagName).toBe('STRONG')
    expect(highlight.closest('p')).toHaveClass('line-clamp-3')
    fireEvent.click(screen.getByRole('button', { name: 'Ver más' }))
    expect(highlight.closest('p')).not.toHaveClass('line-clamp-3')
    expect(screen.getByRole('button', { name: 'Ver historial' })).toBeVisible()
    expect(request).toHaveBeenCalledTimes(1)
  })

  it('reserva tres líneas en el panel de contacto', () => {
    render(<ExpandableObservationText text="Inicio" lines={3} className="text-sm" />)
    expect(screen.queryByRole('button')).toBeNull()
    height = 64
    act(() => measures.forEach(measure => measure()))
    expect(screen.getByText('Inicio')).toHaveClass('line-clamp-3')
    fireEvent.click(screen.getByRole('button', { name: 'Ver más' }))
    expect(screen.getByText('Inicio')).not.toHaveClass('line-clamp-3')
  })

  it('permite leer una observación de asistencia formateada sin abrir el historial de Programas', () => {
    const participant = { id: 'participant', contact_name: 'Ana' } as ProgramParticipant
    const note = { id: 'note', notes: 'Inicio *jueves*\nTarde\nFinal', formatted: true, created_by_name: 'Docente', created_at: first.created_at }
    const onOpen = vi.fn()
    render(<ProgramAttendanceObservationSummary participant={participant}
      draft={{ participant: { status: '', original_status: '', observation_count: 3, observation_preview: [note] } }}
      onOpenObservations={onOpen} />)
    expect(screen.getByText('jueves').tagName).toBe('STRONG')
    fireEvent.click(screen.getByRole('button', { name: 'Ver más' }))
    expect(screen.getByText('jueves').closest('p')).not.toHaveClass('line-clamp-2')
    fireEvent.click(screen.getByRole('button', { name: 'Ver menos' }))
    expect(onOpen).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Ver 3 observaciones de asistencia de Ana' }))
    expect(onOpen).toHaveBeenCalledTimes(1)
  })
})
