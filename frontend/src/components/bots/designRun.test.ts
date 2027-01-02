import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { defaultDesignEngine, designEngines, runDesign, type DesignAttempt } from './designRun'
import { botOptions } from './useBotWorkspace'

vi.mock('@/lib/api', () => ({ api: vi.fn() }))
const request = vi.mocked(api)
const root = '/api/ai-bots/design'
const image = '08f00c39-b532-4d4f-89ad-59c885add350'

function configure(custom: Partial<DesignAttempt> = {}) {
  const controller = new AbortController()
  const data = { profile: { model: 'gpt-6-luna' }, key_revision: 3, question: 'Revisa los temas' }
  const progress = vi.fn()
  const fileError = vi.fn()
  const attempt: DesignAttempt = {
    engine: defaultDesignEngine,
    files: [],
    decisions: [],
    deep: false,
    progress,
    fileError,
    signal: controller.signal,
    ...custom,
  }
  const start = () => runDesign('a', botOptions('a', 'u'), data, attempt, new AbortController().signal)
  return { controller, progress, fileError, start, data }
}

const operation = (status: string, body?: BodyInit | null) => {
  const { operation_id, engine } = JSON.parse(String(body))
  return { success: true, status: 202, data: { success: true, account_id: 'a', operation_id, status, engine } }
}

afterEach(() => {
  request.mockReset()
  vi.useRealTimers()
})

describe('Trabajo privado de diseño', () => {
  it('mantiene una sola operación mientras la síntesis espera el cupo por minuto', async () => {
    vi.useFakeTimers()
    const { start, progress } = configure({ deep: true })
    request
      .mockImplementationOnce(async (_, opts) => operation('reviewing', opts?.body))
      .mockImplementationOnce(async () => {
        const pending = operation('synthesizing', request.mock.calls[0][1]?.body)
        return { ...pending, data: { ...pending.data, rules: 'complete', scenarios: 'complete', waiting_for_capacity: true } }
      })
      .mockImplementationOnce(async () => operation('complete', request.mock.calls[0][1]?.body))
    const result = start()
    await vi.advanceTimersByTimeAsync(1800)
    expect((await result).data?.status).toBe('complete')
    expect(progress).toHaveBeenCalledWith({
      status: 'synthesizing', rules: 'complete', scenarios: 'complete', waiting_for_capacity: true,
    })
    expect(request.mock.calls.filter(([, opts]) => opts?.method === 'POST')).toHaveLength(1)
    expect(request.mock.calls[1][0]).toBe(request.mock.calls[2][0])
  })

  it('una reconexión consulta la misma operación sin repetir el POST ni reducir el esfuerzo', async () => {
    vi.useFakeTimers()
    const { start, progress } = configure({ engine: designEngines[0] })
    request
      .mockResolvedValueOnce({ success: false })
      .mockImplementationOnce(async () => operation('designing', request.mock.calls[0][1]?.body))
      .mockImplementationOnce(async () => operation('complete', request.mock.calls[0][1]?.body))
    const result = start()
    await vi.advanceTimersByTimeAsync(1800)
    expect((await result).data?.status).toBe('complete')
    expect(progress).toHaveBeenCalledWith({ status: 'recovering' })
    const [[path, post], [first], [second]] = request.mock.calls
    const sent = JSON.parse(String(post?.body))
    expect(path).toBe(root)
    expect(post?.method).toBe('POST')
    expect(sent.engine).toEqual({ model: 'gpt-6.3-astra', effort: 'max' })
    expect(sent.profile.model).toBe('gpt-6-luna')
    expect(first).toBe(root + '/reviews/' + sent.operation_id)
    expect(second).toBe(first)
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(1)
  })

  it('adjunta únicamente referencias efímeras a la revisión elegida y no expone nombres', async () => {
    const screenshot = new File(['fixture'], 'nombre-de-cliente.png', { type: 'image/png' })
    const { start } = configure({ files: [screenshot], deep: true, engine: designEngines[1] })
    request
      .mockResolvedValueOnce({ success: true, data: { id: image, size: 1024, account_id: 'a' } })
      .mockImplementationOnce(async (_, options) => operation('partial', options?.body))
    expect((await start()).data?.status).toBe('partial')
    const [[path, upload], [review, options]] = request.mock.calls
    expect(path).toBe(root + '/attachments')
    expect(((upload?.body as FormData).get('file') as File).name).toBe('captura.png')
    expect(review).toBe(root + '/reviews')
    expect(JSON.parse(String(options?.body))).toMatchObject({
      attachments: [image],
      deep_review_confirmed: true,
      engine: { model: 'gpt-6.3-astra', effort: 'low' },
    })
    expect(String(options?.body)).not.toContain(screenshot.name)
    expect(request).toHaveBeenCalledTimes(2)
  })

  it.each([
    { success: false, status: 502, data: { error: 'gateway' } },
    { success: true, status: 202, data: undefined },
  ])('recupera HTTP $status sin cuerpo útil aunque el primer GET se adelante al registro', async response => {
    vi.useFakeTimers()
    const { start } = configure({ deep: true })
    request
      .mockResolvedValueOnce(response)
      .mockResolvedValueOnce({ success: false, status: 404 })
      .mockImplementationOnce(async () => operation('complete', request.mock.calls[0][1]?.body))
    const result = start()
    await vi.advanceTimersByTimeAsync(3000)
    expect((await result).data?.status).toBe('complete')
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(1)
    expect(request.mock.calls[1][0]).toBe(request.mock.calls[2][0])
  })

  it('no reintenta cuando Clarín ya explicó el rechazo ni cuando ha caducado la sesión', async () => {
    for (const rejection of [
      { status: 503, data: { success: false, error: 'No se pudo abrir la clave' } },
      { status: 401, accessInterrupted: true },
      { status: 403 },
    ]) {
      request.mockResolvedValueOnce({ success: false, ...rejection })
      expect(await configure().start()).toMatchObject(rejection)
    }
    expect(request).toHaveBeenCalledTimes(3)
  })

  it('limpia las cargas anteriores cuando falla una imagen sin llamar al diseñador', async () => {
    const files = ['uno', 'dos'].map((name) => new File(['data'], name + '.jpg', { type: 'image/jpeg' }))
    const { start, fileError } = configure({ files })
    request
      .mockResolvedValueOnce({ success: true, data: { id: image, size: 77, account_id: 'a' } })
      .mockResolvedValueOnce({ success: false, status: 422, data: { success: false, error: 'Archivo incorrecto.' } })
      .mockResolvedValueOnce({ success: true })
    expect((await start()).success).toBe(false)
    expect(fileError).toHaveBeenCalledWith(files[1], 'Archivo incorrecto.')
    expect(request.mock.calls[2][0]).toBe(root + '/attachments/' + image)
    expect(request.mock.calls[2][1]?.method).toBe('DELETE')
    expect(request.mock.calls.some(([url]) => url === root)).toBe(false)
  })

  it('cancela por id y rechaza resultados de otra cuenta', async () => {
    const { start, controller } = configure({ deep: true })
    request
      .mockImplementationOnce(async (_, o) => operation('reviewing', o?.body))
      .mockImplementationOnce(async () => operation('cancelled', request.mock.calls[0][1]?.body))
    const pending = start()
    await Promise.resolve()
    controller.abort()
    expect((await pending).data?.status).toBe('cancelled')
    expect(request.mock.calls.at(-1)?.[1]?.method).toBe('DELETE')
    request.mockImplementationOnce(async (_, o) => {
      const result = operation('complete', o?.body)
      result.data.account_id = 'b'
      return result
    })
    expect((await configure().start()).success).toBe(false)
  })
  it('descarta un resultado ya calculado sin confundirlo con una cancelación', async () => {
    const { start, controller } = configure()
    request
      .mockImplementationOnce(async (_, opts) => operation('designing', opts?.body))
      .mockImplementationOnce(async () => operation('discarded', request.mock.calls[0][1]?.body))
    const pending = start()
    await Promise.resolve()
    controller.abort()
    expect((await pending).data).toEqual({ status: 'discarded', submitted: true })
    expect(request.mock.calls.at(-1)?.[1]?.method).toBe('DELETE')
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('descarta un esfuerzo distinto, resultados sin operación y datos inválidos del servidor', async () => {
    for (const patch of [
      { operation_id: undefined },
      { engine: designEngines[0] },
      { success: false },
      { findings: {} },
    ]) {
      request.mockImplementationOnce(async (_, o) => {
        const result = operation('complete', o?.body)
        return { ...result, data: { ...result.data, ...patch } }
      })
      const response = await configure().start()
      expect(response.success).toBe(false)
      expect(response.data?.proposal).toBeUndefined()
    }
    expect(request.mock.calls).toHaveLength(4)
  })
})

it('una desconexión en DELETE no se presenta como cancelación confirmada',async()=>{
  const {start,controller}=configure()
  request.mockImplementationOnce(async(_,o)=>operation('designing',o?.body))
    .mockResolvedValueOnce({success:false,status:404})
  const result=start()
  await Promise.resolve()
  controller.abort()
  expect((await result).error).toMatch(/No pudimos confirmar si la consulta se detuvo/)
  expect(request.mock.calls.filter(([,options])=>options?.method==='POST')).toHaveLength(1)
})

it('un 200 con estado fallido es terminal y no repite el envío',async()=>{
  vi.useFakeTimers()
  const {start}=configure()
  request.mockImplementationOnce(async(_,o)=>operation('designing',o?.body))
    .mockImplementationOnce(async()=>operation('failed',request.mock.calls[0][1]?.body))
  const result=start()
  await vi.advanceTimersByTimeAsync(1000)
  expect((await result).data?.status).toBe('failed')
  expect(request).toHaveBeenCalledTimes(2)
})
