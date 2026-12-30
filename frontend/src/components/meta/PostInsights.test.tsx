import { useState } from 'react'
import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PostInsights } from './PostInsights'
import type { Studio } from './useStudio'

const page = { id: '101', instagram_id: '301', name: 'Estudio', instagram_username: 'estudio', tasks: ['ANALYZE'] }
const post = { id: '987654321012345678', text: 'Retrato', created_at: '', media_type: 'IMAGE', permalink: '', likes: 7, comments: 4 }
const subject = { generation: 'v1', platform: 'instagram', instagram_id: '301', page_id: '101', post_id: post.id }
const checked = '2026-12-20T21:10:00Z'
const result = { generation: 'v1', insights: { ...subject, checked_at: checked, period: 'lifetime', metrics: { views: 846, saved: 0, total_views: 1234 } } }

function Example({ studio, generation = 'v1' }: { studio: Studio; generation?: string }) {
  const [expanded, setExpanded] = useState(false)
  return <PostInsights studio={studio} platform="instagram" page={page} post={post} generation={generation}
    expanded={expanded} toggle={() => setExpanded(v => !v)} />
}

afterEach(cleanup)

describe('Estadísticas por publicación', () => {
  it('solo consulta al abrir la fila o actualizarla, distingue los ceros y conserva el ID completo', async () => {
    const request = vi.fn().mockResolvedValueOnce(result).mockResolvedValue({ ...result, insights: { ...result.insights, metrics: {} } })
    const studio = { request, busy: new Set<string>() } as unknown as Studio
    const pane = render(<Example studio={studio} />)
    expect(request).not.toHaveBeenCalled()
    fireEvent.click(pane.getByRole('button', { name: 'Estadísticas' }))
    expect(await pane.findByText('846')).toBeTruthy()
    expect(request).toHaveBeenCalledWith('post-insights', '/insights', subject)
    expect(pane.getByText('0')).toBeTruthy()
    expect(pane.container.querySelector('time')?.dateTime).toBe(checked)
    expect(pane.queryByText('Cuentas únicas estimadas')).toBeNull()
    expect(pane.queryByText('1234')).toBeNull()
    fireEvent.click(pane.getByRole('button', { name: 'Actualizar estadísticas' }))
    expect(await pane.findByText(/Meta aún no ofrece estadísticas/)).toBeTruthy()
    expect(pane.queryByText('846')).toBeNull()
    fireEvent.click(pane.getByRole('button', { name: 'Estadísticas' }))
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('omite respuestas de otro perfil y permite reintentar tras una denegación', async () => {
    const request = vi.fn().mockRejectedValueOnce(new Error('Falta el permiso de análisis.')).mockResolvedValueOnce({
      ...result, insights: { ...result.insights, instagram_id: '302' },
    })
    const pane = render(<Example studio={{ request, busy: new Set() } as unknown as Studio} />)
    fireEvent.click(pane.getByRole('button', { name: 'Estadísticas' }))
    expect(await pane.findByText('Falta el permiso de análisis.')).toBeTruthy()
    fireEvent.click(pane.getByRole('button', { name: 'Volver a consultar' }))
    expect(await pane.findByText(/Actualiza las publicaciones/)).toBeTruthy()
    expect(pane.queryByText('846')).toBeNull()
  })

  it('descarta datos tardíos si cambió la conexión mientras respondía Meta', async () => {
    let finish!: (value: typeof result) => void
    const request = vi.fn().mockReturnValue(new Promise(resolve => { finish = resolve }))
    const studio = { request, busy: new Set<string>() } as unknown as Studio
    const pane = render(<Example studio={studio} />)
    fireEvent.click(pane.getByRole('button', { name: 'Estadísticas' }))
    pane.rerender(<Example studio={studio} generation="v2" />)
    await act(async () => finish(result))
    expect(pane.queryByText('846')).toBeNull()
    expect(pane.container.querySelector('time')).toBeNull()
  })
})
