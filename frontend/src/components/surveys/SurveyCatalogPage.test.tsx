import { cleanup, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import SurveyTemplatesPage from '@/app/dashboard/surveys/page'

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/lib/api', () => ({
  api: vi.fn(async () => ({
    success: true,
    data: ['Primera', 'Segunda'].map((name, index) => ({
      id: `template-${index}`, name, status: 'active', description: '',
      question_count: 3, instance_count: 1, response_count: 2,
    })),
  })),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  localStorage.removeItem('clarin.surveys.catalog.view.v1')
})

it.each([
  ['list', 375],
  ['cards', 1280],
  ['list', 1280],
  ['compact', 1280],
] as const)('offers one editor link per survey with %s preferred at %i px', async (view, width) => {
  localStorage.setItem('clarin.surveys.catalog.view.v1', view)
  vi.stubGlobal('ResizeObserver', class {
    constructor(private report: (entries: { contentRect: { width: number } }[]) => void) {}
    observe() { this.report([{ contentRect: { width } }]) }
    disconnect() {}
  })
  render(<SurveyTemplatesPage />)

  const items = await screen.findAllByRole('article')
  expect(items).toHaveLength(2)
  items.forEach((item, index) => {
    const name = within(item).getByRole('heading').textContent
    const edit = within(item).getByRole('link', { name: `Editar ${name}` })
    expect(edit).toHaveAttribute('href', `/dashboard/surveys/template-${index}?mode=template`)
    expect(within(item).getByRole('button', { name: `Duplicar ${name}` })).toBeEnabled()
  })
  if (width === 375) expect(within(items[0]).getByText('Preguntas')).toBeInTheDocument()
})
