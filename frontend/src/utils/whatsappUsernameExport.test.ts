// @vitest-environment node
import { describe, expect, it, vi } from 'vitest'
import JSZip from 'jszip'
import * as XLSX from 'xlsx'
import { whatsappUsername } from '@/lib/whatsappUsername'
import { csvTextRows } from './csvExport'
import { exportToCSV, exportToExcel } from './eventExport'
import { generateWordReport } from './eventWordReport'
import { exportProgramParticipants } from './programParticipantsExport'

const saveAs = vi.hoisted(() => vi.fn<(file: Blob, name: string) => void>())
vi.mock('file-saver', () => ({ saveAs }))

const event = { id: 'event', name: 'Encuentro', status: 'active', total_participants: 1 }
const participant = {
  id: 'person', name: 'Ana', status: 'confirmed', whatsapp_username: 'declarado',
  observed_whatsapp_username: '@observado',
}

function downloadedFile() {
  return saveAs.mock.calls.at(-1)![0]
}

describe('Usuario de WhatsApp en exportaciones', () => {
  it('prioriza el usuario observado y evita duplicar el prefijo o inventar un teléfono', () => {
    expect(whatsappUsername(null)).toBe('')
    expect(whatsappUsername({})).toBe('')
    expect(whatsappUsername(participant)).toBe('@observado')
    expect(whatsappUsername({ observed_whatsapp_username: ' ', whatsapp_username: ' @declarado ' })).toBe('@declarado')
  })

  it('protege texto de fórmulas en CSV sin cambiar las cifras', async () => {
    const row = { count: -1, name: '\t=1+2', phone: '+00555', note: '-texto' }
    expect(csvTextRows([row])[0]).toEqual({ count: -1, name: "'\t=1+2", phone: "'+00555", note: "'-texto" })
    exportToCSV(event, [participant])
    const csv = await downloadedFile().text()
    expect(csv).toContain('Teléfono,Usuario de WhatsApp,Email')
    expect(csv).toContain(",,'@observado,")
    expect(csv).not.toContain('declarado')
  })

  it('conserva el usuario como texto y el teléfono vacío en Excel de eventos', async () => {
    exportToExcel(event, [participant])
    const sheet = XLSX.read(await downloadedFile().arrayBuffer()).Sheets.Participantes
    expect(sheet.E2.v).toBe('')
    expect(sheet.F1.v).toBe('Usuario de WhatsApp')
    expect(sheet.F2).toMatchObject({ t: 's', v: '@observado' })
    expect(sheet.F2.f).toBeUndefined()
  })

  it('mantiene teléfono y usuario separados dentro del filtro de programas', async () => {
    exportProgramParticipants({
      ...event, status: 'active', account_id: 'account', description: '', color: '',
      created_by: '', created_at: '', updated_at: '',
    }, [{
      id: 'person', contact_id: 'c', program_id: 'p', status: 'active', enrolled_at: '',
      contact_phone: '+00555', whatsapp_username: 'declarado',
    }])
    const sheet = XLSX.read(await downloadedFile().arrayBuffer()).Sheets.Participantes
    expect(sheet.C2.v).toBe('+00555')
    expect(sheet.D1.v).toBe('Usuario de WhatsApp')
    expect(sheet.D2).toMatchObject({ t: 's', v: '@declarado' })
    expect(sheet['!autofilter']?.ref).toBe('A1:G2')
  })

  it.each(['basico', 'detallado', 'completo'] as const)('incluye la columna en Word %s', async detail => {
    await generateWordReport({ event, participants: [participant], style: 'gerencia', detail })
    const zip = await JSZip.loadAsync(await downloadedFile().arrayBuffer())
    const document = await zip.file('word/document.xml')!.async('string')
    expect(document).toContain('Usuario de WhatsApp')
    expect(document).toContain('@observado')
    expect(document).not.toContain('declarado')
    if (detail === 'completo') expect(document).toContain('WhatsApp @observado')
  })
})
