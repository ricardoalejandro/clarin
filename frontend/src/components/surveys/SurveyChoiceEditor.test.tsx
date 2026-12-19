import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import SurveyDetailPage from '@/app/dashboard/surveys/[id]/page'

const api = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({ api, apiBlob: vi.fn() }))
vi.mock('next/navigation', () => ({
  useParams: () => ({ id: 'qa' }),
  useSearchParams: () => new URLSearchParams('mode=template'),
  useRouter: () => ({ push: vi.fn() }),
}))
vi.mock('@nivo/bar', () => ({ ResponsiveBar: () => null }))
vi.mock('@nivo/pie', () => ({ ResponsivePie: () => null }))
vi.mock('@nivo/radar', () => ({ ResponsiveRadar: () => null }))

afterEach(() => { cleanup(); api.mockReset() })

async function setup(type: 'single_choice' | 'multiple_choice') {
  const measurement = type === 'single_choice' ? { dimension_key: 'a', weight: 1, option_scores: { A: 1, B: 2, C: 3 } } : undefined
  const questions = [
    { id: 'a', type, title: 'Origen', config: { options: ['A', 'B', 'C'], measurement }, logic_rules: [{ operator: 'eq', value: 'B', jump_to: 'b' }] },
    { id: 'b', type: 'short_text', title: 'Destino', config: {}, logic_rules: [] },
  ]
  api.mockImplementation(async (url: string, init?: RequestInit) => {
    if (init?.method === 'PUT') return { success: true, data: { questions: JSON.parse(String(init.body)), revision: 2 } }
    return { success: true, data: url.endsWith('/questions') ? questions : { id: 'qa', name: 'Plantilla', revision: 1 } }
  })
  render(<SurveyDetailPage />)
  return screen.findByLabelText('Opción de la regla 1')
}

const writes = () => api.mock.calls.filter(([, init]) => init?.method === 'PUT')

it('requires an explicit new target after rename and preserves distinct scores across transient label collisions', async () => {
  const rule = await setup('single_choice')
  const input = screen.getByLabelText('Opción 2')
  const save = screen.getByRole('button', { name: 'Guardar' })
  fireEvent.change(input, { target: { value: 'A' } })
  fireEvent.change(input, { target: { value: 'AB' } })
  expect(rule).toHaveValue('')
  expect(rule).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByRole('alert')).toHaveTextContent('Revisa la opción «B»')
  fireEvent.click(save)
  expect(writes()).toHaveLength(0)
  fireEvent.change(rule, { target: { value: 'AB' } })
  expect(rule).toHaveAttribute('aria-invalid', 'false')
  fireEvent.click(save)
  await waitFor(() => expect(writes()).toHaveLength(1))
  const [saved] = JSON.parse(writes()[0][1].body)
  expect(saved.config.measurement.option_scores).toEqual({ A: 1, AB: 2, C: 3 })
  expect(saved.logic_rules[0]).toEqual({ operator: 'eq', value: 'AB', jump_to: 'b' })
  expect(saved).not.toHaveProperty('draftScores')
})

it('matches trimmed options and flags a removed multiple choice until its rule is removed', async () => {
  const rule = await setup('multiple_choice')
  fireEvent.change(screen.getByLabelText('Opción 2'), { target: { value: ' B ' } })
  expect(rule).toHaveValue(' B ')
  fireEvent.click(screen.getByLabelText('Eliminar opción 2'))
  expect(rule).toHaveValue('')
  fireEvent.click(screen.getByRole('button', { name: 'Guardar' }))
  expect(writes()).toHaveLength(0)
  fireEvent.click(screen.getByLabelText('Eliminar regla 1'))
  fireEvent.click(screen.getByRole('button', { name: 'Guardar' }))
  await waitFor(() => expect(writes()).toHaveLength(1))
  expect(JSON.parse(writes()[0][1].body)[0].logic_rules).toEqual([])
})
