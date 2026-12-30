'use client'

import { useMemo, useState } from 'react'
import { focusOverflow } from './focusOverflow'
import { ArrowUpRight, Check, ChevronRight, Copy, Download, LockKeyhole, Table2 } from 'lucide-react'
import { dataURLCSV, fieldTitle, metaPreviewURL, resultBlocks, resultRows } from './ads'
import { iconButton, subtle } from './Controls'
import type { AdResult, Fields } from './model'
import { studioQuiet } from './StudioDialog'

const display = (val: unknown) => val == null ? '—' : typeof val === 'boolean' ? val ? 'Sí' : 'No' :
  typeof val === 'object' ? JSON.stringify(val) : String(val)
const exportFile = (content: string, name: string, type: string) => {
  const url = URL.createObjectURL(new Blob([content], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 500)
}
function Metrics({ rows }: { rows: Fields[] }) {
  const [selected, setSelected] = useState('')
  const metrics = ['spend', 'impressions', 'reach', 'clicks', 'ctr', 'cpm', 'conversions'].filter(key =>
    rows.some(row => row[key] != null && Number.isFinite(Number(row[key]))))
  const key = metrics.includes(selected) ? selected : metrics[0]
  if (!key || rows.length < 2) return null
  const values = rows.map(row => ({
    name: String(row.name || row.campaign_name || row.date_start || row.id || '—'), value: row[key] == null ? NaN : Number(row[key]),
  })).filter(item => Number.isFinite(item.value) && item.value >= 0).sort((a,b) => b.value - a.value).slice(0, 5)
  if (!values.length) return null
  return <div className="space-y-2 rounded-xl border border-slate-100 p-3">
    <div className="flex flex-wrap items-center gap-1.5">{metrics.map(metric => <button key={metric} type="button" aria-pressed={key === metric}
      onClick={() => setSelected(metric)} className={'min-h-9 rounded-lg px-2.5 text-xs font-medium ' + (metric === key ? 'bg-emerald-50 text-emerald-800' : 'text-slate-500 hover:bg-slate-100')}>
      {fieldTitle(metric)}</button>)}</div>
    {values.map((item, i) => <div key={i} className="space-y-1 px-1 pb-1 text-xs">
      <div className="flex gap-3"><span className="flex-1 truncate" title={item.name}>{item.name}</span>
        <strong className="tabular-nums">{item.value.toLocaleString('es-PE', { maximumFractionDigits: 4 })}</strong></div>
      <span className="block h-1.5 overflow-hidden rounded-full bg-slate-100"><span className="block h-full rounded-full bg-emerald-600" style={{ width: (item.value / (values[0].value || 1)) * 100 + '%' }} /></span>
    </div>)}
  </div>
}

function UploadInstructions({ raw }: { raw: string }) {
  const [visible, setVisible] = useState(false)
  return <div className="space-y-2 rounded-xl bg-slate-50 p-3 text-[13px] leading-5 text-slate-700">
    <h3 className="flex items-center gap-2 font-medium text-slate-900"><LockKeyhole size={15} aria-hidden />Carga externa</h3>
    <p>El enlace y las cabeceras pueden permitir una carga temporal. No los compartas.
      Completa la carga fuera de Clarín antes de que caduquen y conserva el código de finalización que devuelva Meta.</p>
    <button type="button" aria-expanded={visible} className={studioQuiet + ' !px-0 text-emerald-800'} onClick={() => setVisible(v => !v)}>
      {visible ? 'Ocultar instrucciones' : 'Mostrar instrucciones de Meta'}</button>
    {visible && <pre ref={focusOverflow} className="focus-visible:outline-emerald-700 focus-visible:-outline-offset-2 max-h-72 overflow-auto whitespace-pre-wrap rounded-xl bg-white p-3 text-xs [overflow-wrap:anywhere]">{raw}</pre>}
  </div>
}

export function AdResultView({ output, action, useRow }: { output: AdResult; action?: string; useRow?: (row: Fields) => void }) {
  const [limit, setLimit] = useState(15)
  const [copied, setCopied] = useState(false)
  const { data, message } = useMemo(() => resultBlocks(output), [output])
  const rows = useMemo(() => resultRows(data), [data])
  const keys = [...new Set(rows.flatMap(item => Object.keys(item)))].slice(0, 12)
  const raw = useMemo(() => JSON.stringify(output, null, 2), [output])
  if (action === 'ads_create_upload_url') return <UploadInstructions raw={raw} />
  const present = (value: unknown) => {
    const href = action === 'ads_get_ad_preview' && metaPreviewURL(value)
    return href ? <a href={href} rel="noopener noreferrer" target="_blank" referrerPolicy="no-referrer"
      className="inline-flex min-h-11 items-center gap-1 font-medium text-emerald-800 hover:underline">
      Abrir vista previa en Meta <ArrowUpRight size={15} aria-hidden /></a> : display(value)
  }
  const choose = useRow && rows.some(r => r.id || r.account_id || r.ad_account_id)
  return <div className="min-w-0 space-y-3">
    <div className="flex flex-wrap items-center gap-1">
      <h3 className="mr-auto flex items-center gap-1.5 text-sm font-semibold text-slate-800"><Table2 size={16} aria-hidden />Resultado</h3>
      {!!rows.length && <button type="button" className={studioQuiet + ' !px-2 !text-xs'} title="Hasta 250 filas y 100 columnas. El JSON contiene la respuesta completa."
        onClick={() => exportFile(dataURLCSV(rows), 'meta-vista.csv', 'text/csv;charset=utf-8')}>
        <Download size={15} aria-hidden />CSV · {rows.length}
      </button>}
      <button type="button" className={iconButton} title="Copiar respuesta" aria-label="Copiar respuesta" onClick={async () => {
        try { await navigator.clipboard.writeText(raw); setCopied(true) } catch { setCopied(false) }
      }}>{copied ? <Check size={15} /> : <Copy size={15} />}</button>
    </div>
    <Metrics rows={rows} />
    {!!keys.length && <div className="overflow-hidden rounded-xl border border-slate-200">
      <div tabIndex={0} role="region" aria-label="Datos de Meta" className="max-h-80 overflow-auto overscroll-contain">
        <table className="w-full border-collapse text-left text-xs">
          <thead className="sticky top-0 bg-slate-50 text-slate-600"><tr>
            {choose && <th className="whitespace-nowrap p-2.5 font-medium">Usar</th>}
            {keys.map(key => <th key={key} className="whitespace-nowrap p-2.5 font-medium">{fieldTitle(key)}</th>)}
          </tr></thead>
          <tbody className="divide-y divide-slate-100">{rows.slice(0, limit).map((row, i) => <tr key={i} className="hover:bg-slate-50">
            {choose && <td><button type="button" disabled={!row.id && !row.account_id && !row.ad_account_id}
              className={iconButton + ' text-emerald-700'} onClick={() => useRow(row)} aria-label={'Usar ' + String(row.name || row.id || row.account_id || row.ad_account_id)}><ChevronRight size={16} /></button></td>}
            {keys.map(key => <td key={key} title={display(row[key])} className="max-w-64 truncate whitespace-nowrap p-2.5 tabular-nums text-slate-800">{present(row[key])}</td>)}
          </tr>)}</tbody>
        </table>
      </div>
      {limit < rows.length && <button type="button" className={studioQuiet + ' w-full !text-xs'} onClick={() => setLimit(v => v + 25)}>Mostrar más filas</button>}
    </div>}
    {!rows.length && data !== undefined && <p className={subtle + ' [overflow-wrap:anywhere]'}>{typeof data === 'string' ? present(data) : 'Meta no devolvió filas para esta consulta.'}</p>}
    {message && <p className="max-h-80 overflow-auto whitespace-pre-wrap text-sm leading-6 [overflow-wrap:anywhere]">{present(message)}</p>}
    <details className="text-xs text-slate-600">
      <summary className="cursor-pointer py-3">Respuesta completa</summary>
      <button type="button" className={studioQuiet + ' !text-xs'} onClick={() => exportFile(raw, 'meta-respuesta.json', 'application/json')}>Descargar JSON</button>
      <pre ref={focusOverflow} className="focus-visible:outline-emerald-700 focus-visible:-outline-offset-2 max-h-72 overflow-auto rounded-xl bg-slate-50 p-3 text-xs leading-5">{raw.length > 100000 ? raw.slice(0,100000) + '…' : raw}</pre>
    </details>
  </div>
}
